//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// TaskDiffRouteName is the dock route name of the diff tab of a task.
const TaskDiffRouteName = "task_diff"

// TaskDiffFileRouteName is the dock route name of the diff tab of one file of a task.
const TaskDiffFileRouteName = "task_diff_file"

// msgDiffUnavailable answers a diff that cannot be read. The read error is logged, not shown: its text is internal.
var msgDiffUnavailable = i18n.Msg{
	En: "The diff of the task could not be read.",
	Es: "No se pudo leer el diff de la tarea.",
	Zh: "无法读取任务的差异。",
	De: "Der Diff der Aufgabe konnte nicht gelesen werden.",
	Fr: "Le diff de la tâche n’a pas pu être lu.",
}

// msgDiffFileUnchanged answers the diff tab of a file that the diff of the task does not contain (anymore).
var msgDiffFileUnchanged = i18n.Msg{
	En: "This file has no changes.",
	Es: "Este fichero no tiene cambios.",
	Zh: "此文件没有更改。",
	De: "Diese Datei hat keine Änderungen.",
	Fr: "Ce fichier n’a pas de modifications.",
}

// msgDiffTabPlain names the diff tab when the task cannot be read, so the title does not show a failure.
var msgDiffTabPlain = i18n.Msg{En: "Diff", Es: "Diff", Zh: "差异", De: "Diff", Fr: "Diff"}

// msgInvalidReportAction answers a report action that is not one of the reports of the task.
var msgInvalidReportAction = i18n.Msg{
	En: "Unknown report action.",
	Es: "Acción de informe desconocida.",
	Zh: "未知的变更报告操作。",
	De: "Unbekannte Berichtsaktion.",
	Fr: "Action de rapport inconnue.",
}

// msgChangesReport names the diff report when the task it belongs to cannot be read, so the report does not show
// an empty title.
var msgChangesReport = i18n.Msg{En: "Changes report", Es: "Informe de cambios", Zh: "变更报告", De: "Änderungsbericht", Fr: "Rapport de modifications"}

// msgExplanationFailed answers an explained report whose explanation job ended without an overview. The job error is
// not shown: its text is internal.
var msgExplanationFailed = i18n.Msg{
	En: "The explanation of the changes could not be generated. Close this and try again.",
	Es: "No se pudo generar la explicación de los cambios. Cierra esto e inténtalo de nuevo.",
	Zh: "无法生成更改说明。请关闭后重试。",
	De: "Die Erklärung der Änderungen konnte nicht erstellt werden. Schließe dies und versuche es erneut.",
	Fr: "L’explication des modifications n’a pas pu être générée. Fermez ceci et réessayez.",
}

// msgExplanationUnavailable answers an explained report whose explanation job is unknown, for instance after a restart
// of the server.
var msgExplanationUnavailable = i18n.Msg{
	En: "The explanation of the changes is no longer available. Close this and ask again.",
	Es: "La explicación de los cambios ya no está disponible. Cierra esto y vuelve a pedirla.",
	Zh: "更改说明已不可用。请关闭后重新请求。",
	De: "Die Erklärung der Änderungen ist nicht mehr verfügbar. Schließe dies und frage erneut an.",
	Fr: "L’explication des modifications n’est plus disponible. Fermez ceci et relancez la demande.",
}

// msgExplanationNoWorktree answers an explained report of a task without worktree: it has no files to explain.
var msgExplanationNoWorktree = i18n.Msg{
	En: "The task has no worktree, so its changes cannot be explained.",
	Es: "La tarea no tiene worktree, así que sus cambios no se pueden explicar.",
	Zh: "该任务没有工作树，因此无法解释其更改。",
	De: "Die Aufgabe hat keinen Worktree, daher können ihre Änderungen nicht erklärt werden.",
	Fr: "La tâche n’a pas de worktree, ses modifications ne peuvent donc pas être expliquées.",
}

// TaskGetter reads a task: the title of the tab and whether the task exists. The application use case satisfies it.
type TaskGetter interface {
	Execute(ctx context.Context, id models.TaskID) (models.Task, error)
}

// TaskDiffGetter reads the diff of a task against its base. *application.GetTaskDiff satisfies it.
type TaskDiffGetter interface {
	Execute(ctx context.Context, id models.TaskID) (models.TaskDiff, error)
}

// TaskDiffPanelGetter reads the diff of one repository of a task, and lists the repositories of the task that the
// diff panel shows as tabs. *application.GetTaskDiff satisfies it.
type TaskDiffPanelGetter interface {
	ExecuteFor(ctx context.Context, id models.TaskID, project string) (models.TaskDiff, error)
	Repos(ctx context.Context, id models.TaskID) ([]application.TaskRepo, error)
}

// taskDiff is what the diff tab reads of a task: the task, its diff in the repository asked for, its repositories, and the
// repository that was asked for.
type taskDiff struct {
	task  models.Task
	diff  models.TaskDiff
	repos []application.TaskRepo
	repo  application.TaskRepo
}

// DiffExplanations runs the step-by-step explanation of the diff of a task. *application.ExplainDiff satisfies it.
type DiffExplanations interface {
	Start(input application.ExplainDiffInput)
	Snapshot(id models.TaskID) (models.DiffExplanation, bool)
	Cancel(id models.TaskID)
}

// DiffUseCases are what the diff tab reads. Explain generates the explanations of the report with explanations.
type DiffUseCases struct {
	Get     TaskGetter
	Diff    TaskDiffPanelGetter
	Explain DiffExplanations
}

// DiffHandlers serves the diff tab of a task and the view that its layout controls swap.
type DiffHandlers struct {
	uc DiffUseCases
}

// NewDiffHandlers builds the handlers over the use cases.
func NewDiffHandlers(uc DiffUseCases) *DiffHandlers {
	return &DiffHandlers{uc: uc}
}

// Tabs returns the dock route of the diff tab. The module registers it with the other tabs of the tasks.
func (h *DiffHandlers) Tabs() []dock.Route {
	return []dock.Route{
		{
			Name:    TaskDiffRouteName,
			Pattern: "/tasks/{id}/diff",
			Icon:    "±",
			Title: func(ctx context.Context, params dock.Params) string {
				return h.title(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.tab(ctx, params["id"])
			},
		},
		{
			Name:    TaskDiffFileRouteName,
			Pattern: "/tasks/{id}/diff/file/{path...}",
			Icon:    "±",
			Title: func(_ context.Context, params dock.Params) string {
				return path.Base(params["path"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.fileTab(ctx, params["id"], params["path"])
			},
		},
	}
}

// Mount registers the view of the diff and the actions of its printable report. The layout controls answer the
// view with a layout in the query; the report actions answer the report that swaps the view.
func (h *DiffHandlers) Mount(r chi.Router) {
	r.Get("/tasks/{id}/diff/view", h.view)
	r.Get("/tasks/{id}/diff/report", h.report)
}

// title is the tab title: the title of the task, or the plain name when the task cannot be read.
func (h *DiffHandlers) title(ctx context.Context, rawID string) string {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return msgDiffTabPlain.T(ctx)
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil || task.Title == "" {
		return msgDiffTabPlain.T(ctx)
	}
	return pages.DiffTabTitle(ctx, task.Title)
}

// tab renders the diff tab of a task in the default layout. A task that no longer exists says so.
func (h *DiffHandlers) tab(ctx context.Context, rawID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(msgInvalidTask.T(ctx))
	}
	if _, err := h.uc.Get.Execute(ctx, id); err != nil {
		return diffFailure(ctx, id, err)
	}
	view, err := h.load(ctx, id, newScope(), state.DefaultDiffLayout())
	if err != nil {
		return diffFailure(ctx, id, err)
	}
	return pages.TaskDiffPage(view)
}

// fileTab renders the diff of one file of a task with the card of the diff tab. A file the diff does not contain says so.
func (h *DiffHandlers) fileTab(ctx context.Context, rawID string, file string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(msgInvalidTask.T(ctx))
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil {
		return diffFailure(ctx, id, fmt.Errorf("read the task of the diff: %w", err))
	}
	repos, err := h.uc.Diff.Repos(ctx, id)
	if err != nil {
		return diffFailure(ctx, id, fmt.Errorf("read the repositories of the task: %w", err))
	}
	layout, inside, found := fileLayout(repos, file)
	if !found {
		return shared.ErrorText(msgDiffFileUnchanged.T(ctx))
	}
	// The repositories are read once: the layout was resolved from them and the diff reads inside the one it names.
	read, err := h.readIn(ctx, id, task, repos, layout.Project)
	if err != nil {
		return diffFailure(ctx, id, err)
	}
	view := h.buildView(ctx, id, read, newScope(), layout)
	for _, candidate := range view.Files {
		if candidate.Path == inside {
			return pages.TaskDiffFilePage(candidate, view)
		}
	}
	return shared.ErrorText(msgDiffFileUnchanged.T(ctx))
}

// fileLayout resolves the repository of a file of the changes panel. A single-project task has no folder in the path of
// its files. A multi-project task addresses a file with the folder of its repository as first segment, so the layout
// asks for that repository and the file is looked up by its path inside it. found is false when no repository has the folder.
func fileLayout(repos []application.TaskRepo, file string) (layout state.DiffLayout, inside string, found bool) {
	layout = state.DefaultDiffLayout()
	if len(repos) <= 1 {
		return layout, file, true
	}
	folder, rest, _ := strings.Cut(file, "/")
	for i, repo := range repos {
		if repo.Folder() != folder {
			continue
		}
		if i > 0 {
			layout = layout.WithProject(repo.WorkspaceID)
		}
		return layout, rest, true
	}
	return layout, file, false
}

// view answers the diff view in the layout of the query, for the instance named by its scope.
func (h *DiffHandlers) view(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(msgInvalidTask.T(ctx)))
		return
	}
	query := r.URL.Query()
	scope := state.SanitizeScope(query.Get("scope"))
	layout := state.ParseDiffLayout(query)
	view, err := h.load(ctx, id, scope, layout)
	if err != nil {
		// The region answers with its controls and the failure in them, so a failed read does not take the layout away.
		failed := state.DiffView{Scope: scope, TaskID: id.String(), Layout: layout, Failure: diffFailureText(ctx, id, err)}
		web.Render(w, r, http.StatusOK, components.DiffView(failed))
		return
	}
	web.Render(w, r, http.StatusOK, components.DiffView(view))
}

// report answers a printable report action of the task: the plain report renders the changes without
// explanations, the explained one asks the agent to explain them and waits for its answer, and the close stops the
// report. Each action answers the view of the task, so the overlay of the report swaps the region that asked.
func (h *DiffHandlers) report(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(msgInvalidTask.T(ctx)))
		return
	}
	query := r.URL.Query()
	scope := state.SanitizeScope(query.Get("scope"))
	layout := state.ParseDiffLayout(query)
	var comp templ.Component
	switch query.Get("action") {
	case "plain":
		comp = h.plain(ctx, id, scope, layout)
	case "explained":
		comp = h.explained(ctx, id, scope, layout)
	case "poll":
		comp = h.polled(ctx, id, scope, layout)
	case "close":
		comp = h.closed(ctx, id, scope, layout)
	default:
		comp = shared.ErrorText(msgInvalidReportAction.T(ctx))
	}
	web.Render(w, r, http.StatusOK, comp)
}

// plain renders the printable report without the explanation of the agent: the title, the commits, the summary and
// the patch grouped per file of the diff.
func (h *DiffHandlers) plain(ctx context.Context, id models.TaskID, scope string, layout state.DiffLayout) templ.Component {
	view, err := h.load(ctx, id, scope, layout)
	if err != nil {
		return diffFailure(ctx, id, err)
	}
	view.Report = state.DiffReport{TaskID: id.String()}.OpenPlain()
	return components.DiffView(view)
}

// explained starts the explanation job of the diff and answers the report that waits for its first progress. A task
// without worktree has no files to explain, and a diff without changes starts no job.
func (h *DiffHandlers) explained(ctx context.Context, id models.TaskID, scope string, layout state.DiffLayout) templ.Component {
	read, err := h.read(ctx, id, layout.Project)
	if err != nil {
		return diffFailure(ctx, id, err)
	}
	view := h.buildView(ctx, id, read, scope, layout)
	if view.Diff.Patch == "" && len(view.Diff.Commits) == 0 {
		return components.DiffView(view)
	}
	report := state.DiffReport{TaskID: id.String()}.RequestExplanation()
	// The explanation reads the repository the view shows: its worktree holds the files of the diff.
	if read.repo.WorktreePath == "" {
		report = report.WithFailure(msgExplanationNoWorktree.T(ctx))
	} else {
		h.uc.Explain.Start(application.ExplainDiffInput{
			TaskID:   id,
			Dir:      read.repo.WorktreePath,
			Title:    read.task.Title,
			Language: i18n.StateFrom(ctx).Locale.Code(),
			Diff:     read.diff,
		})
		report = h.withProgress(ctx, report, id)
	}
	view.Report = report
	return components.DiffView(view)
}

// polled answers the report that waits for the explanation job: the progress of the job renders as it is written, and
// the poll stops once the job is complete.
func (h *DiffHandlers) polled(ctx context.Context, id models.TaskID, scope string, layout state.DiffLayout) templ.Component {
	read, err := h.read(ctx, id, layout.Project)
	if err != nil {
		return diffFailure(ctx, id, err)
	}
	view := h.buildView(ctx, id, read, scope, layout)
	view.Report = h.withProgress(ctx, state.DiffReport{TaskID: id.String()}.RequestExplanation(), id)
	return components.DiffView(view)
}

// withProgress reads the progress of the explanation job of the task into the report. A job that is unknown, for
// instance after a restart of the server, or that ended without an overview, fails the report with the reason.
func (h *DiffHandlers) withProgress(ctx context.Context, report state.DiffReport, id models.TaskID) state.DiffReport {
	snapshot, known := h.uc.Explain.Snapshot(id)
	if !known {
		return report.WithFailure(msgExplanationUnavailable.T(ctx))
	}
	report = report.WithExplanation(explanationFromDomain(snapshot))
	if snapshot.Failed {
		report = report.WithFailure(msgExplanationFailed.T(ctx))
	}
	return report
}

// explanationFromDomain maps the progress of the explanation job to the state of the report.
func explanationFromDomain(snapshot models.DiffExplanation) state.Explanation {
	files := make(map[string]state.FileNotes, len(snapshot.Files))
	for name, file := range snapshot.Files {
		files[name] = state.FileNotes{Summary: file.Summary, Hunks: file.Hunks}
	}
	return state.Explanation{
		Overview:    snapshot.Overview,
		Files:       files,
		Total:       snapshot.FilesTotal,
		Done:        snapshot.FilesDone,
		FilesFailed: snapshot.FilesFailed,
		Complete:    snapshot.Done,
		Failed:      snapshot.Failed,
	}
}

// closed stops the explanation job of the task and answers the task with its diff again, without the report: the
// diff view that replaces the report answers again with the summary and the file cards of the task diff.
func (h *DiffHandlers) closed(ctx context.Context, id models.TaskID, scope string, layout state.DiffLayout) templ.Component {
	h.uc.Explain.Cancel(id)
	read, err := h.read(ctx, id, layout.Project)
	if err != nil {
		return diffFailure(ctx, id, err)
	}
	view := h.buildView(ctx, id, read, scope, layout)
	view.Report = state.DiffReport{TaskID: id.String()}.Close()
	return components.DiffView(view)
}

// load reads the task and its diff in the repository of the layout, and builds the view of them.
func (h *DiffHandlers) load(ctx context.Context, id models.TaskID, scope string, layout state.DiffLayout) (state.DiffView, error) {
	read, err := h.read(ctx, id, layout.Project)
	if err != nil {
		return state.DiffView{}, err
	}
	return h.buildView(ctx, id, read, scope, layout), nil
}

// read reads the task, its repositories and its diff in the repository that the project names ("" is the primary). The
// repository is resolved here, once, for the view and the explained report alike: a project the task does not have fails
// the read, so no report shows the diff of an unknown folder.
func (h *DiffHandlers) read(ctx context.Context, id models.TaskID, project string) (taskDiff, error) {
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil {
		return taskDiff{}, fmt.Errorf("read the task of the diff: %w", err)
	}
	repos, err := h.uc.Diff.Repos(ctx, id)
	if err != nil {
		return taskDiff{}, fmt.Errorf("read the repositories of the task: %w", err)
	}
	return h.readIn(ctx, id, task, repos, project)
}

// readIn reads the diff of the repository that the project names among the repositories already read for the task.
func (h *DiffHandlers) readIn(ctx context.Context, id models.TaskID, task models.Task, repos []application.TaskRepo, project string) (taskDiff, error) {
	repo, err := application.TaskRepoFor(repos, project)
	if err != nil {
		return taskDiff{}, fmt.Errorf("resolve the repository of the diff: %w", err)
	}
	diff, err := h.uc.Diff.ExecuteFor(ctx, id, project)
	if err != nil {
		return taskDiff{}, fmt.Errorf("read the diff of the task: %w", err)
	}
	return taskDiff{task: task, diff: diff, repos: repos, repo: repo}, nil
}

// buildView builds the view of a task and its diff. The files can be edited while the task has its worktree. A
// multi-project task lists its repositories as tabs, and its files are addressed with the folder of their repository.
func (h *DiffHandlers) buildView(ctx context.Context, id models.TaskID, read taskDiff, scope string, layout state.DiffLayout) state.DiffView {
	view := state.NewDiffView(scope, id.String(), dto.TaskDiffFromDomain(read.diff), layout)
	view.CanEdit = read.task.Status.HasWorktree()
	view.Title = read.task.Title
	if view.Title == "" {
		view.Title = msgChangesReport.T(ctx)
	}
	if len(read.repos) > 1 {
		for _, repo := range read.repos {
			view.Projects = append(view.Projects, state.DiffProject{WorkspaceID: repo.WorkspaceID, Label: repo.Folder()})
		}
		view.Folder = read.repo.Folder()
	}
	return view
}

// diffFailure answers why a diff cannot be shown in the full tab: a task that no longer exists says so, and any other
// failure is answered in the request language.
func diffFailure(ctx context.Context, id models.TaskID, err error) templ.Component {
	if errors.Is(err, werrors.NotFound("")) {
		return components.TaskGone()
	}
	return shared.ErrorText(diffFailureText(ctx, id, err))
}

// diffFailureText is the message of a diff that cannot be shown, in the request language. A read failure is logged
// with the task it belongs to; its text is internal, so it is not shown.
func diffFailureText(ctx context.Context, id models.TaskID, err error) string {
	if errors.Is(err, werrors.NotFound("")) {
		return components.TaskGoneText(ctx)
	}
	slog.Error("could not read the diff of the task", "task", id.String(), "error", err)
	return msgDiffUnavailable.T(ctx)
}
