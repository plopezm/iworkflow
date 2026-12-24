//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// TaskDetailRouteName is the dock route name of the detail page of a task.
const TaskDetailRouteName = "task_detail"

// AttachmentLister lists the images of a task. *application.ListTaskAttachments satisfies it.
type AttachmentLister interface {
	Execute(ctx context.Context, id models.TaskID) ([]models.StoredAttachment, error)
}

// TaskMerger integrates the branch of a task into its base. *application.MergeTask satisfies it.
type TaskMerger interface {
	Execute(ctx context.Context, id models.TaskID) (models.MergeOutcome, error)
}

// MergePreviewer tells whether merging a task only cleans up its worktree. *application.PreviewMerge satisfies it.
type MergePreviewer interface {
	Execute(ctx context.Context, id models.TaskID) (application.MergePreviewResult, error)
}

// RelatedProjectsSetter replaces the related projects of a task. *application.SetTaskRelatedProjects satisfies it.
type RelatedProjectsSetter interface {
	Execute(ctx context.Context, id models.TaskID, workspaceIDs []string) (application.SetRelatedProjectsResult, error)
}

// RelatedProjectsLister lists the workspaces a task relates to. *application.ListTaskRelatedProjects satisfies it.
type RelatedProjectsLister interface {
	Execute(ctx context.Context, id models.TaskID) ([]models.WorkspaceRef, error)
}

// WorkspaceLister lists every workspace. outbound.WorkspaceLookup satisfies it.
type WorkspaceLister interface {
	List(ctx context.Context) ([]models.WorkspaceRef, error)
}

// DetailUseCases are what the detail page reads and changes. Panels are the project views of the Files and Changes
// tabs; the composition root injects them.
type DetailUseCases struct {
	// ViewModes resolves the view mode a task is shown with: its own, or the default agent mode of the user.
	// Without it a task shows with the mode it stores.
	ViewModes       ViewModeResolver
	Get             TaskGetter
	Events          HistoryReader
	ListAttachments AttachmentLister
	Panels          ProjectPanels
	CommittedDiff   TaskDiffGetter
	Start           *application.StartTask
	Abort           *application.AbortTask
	Resume          *application.ResumeTask
	NewSession      *application.NewSession
	Finish          FinishUseCase
	Reset           *application.ResetTask
	Discard         *application.DiscardTask
	Delete          *application.DeleteTask
	Merge           TaskMerger
	// MergePreview decides the label of the merge action; without it the action always says merge.
	MergePreview MergePreviewer
	Subagents    SubagentsReader
	// SetRelatedProjects, ListRelatedProjects and Workspaces drive the related projects section of the actions tab;
	// without any of them the section is not shown.
	SetRelatedProjects  RelatedProjectsSetter
	ListRelatedProjects RelatedProjectsLister
	Workspaces          WorkspaceLister
	// ListProjects reads the editable projects of a task, so the actions tab lists the projects involved. Optional: nil
	// (or a single-project task) shows no section.
	ListProjects StoredProjects
	// HookStrip shows the status of the hooks of the workspace of a task and toggles their skip for it. Optional: nil
	// shows no strip and offers no toggle.
	HookStrip outbound.HookStrip
	// Memory reads the Memory panel of a task: the recent memories of its Engram project. Optional: nil shows no panel.
	Memory TaskMemoryLister
	// Capabilities tells whether the runtime of a task answers btw questions, which shows the btw entry of the transcript.
	// BtwThreads reads the btw thread the page restores on a reload. Both are optional: nil shows no btw.
	Capabilities RuntimeCapabilityReader
	BtwThreads   BtwThreadReader
	// BtwQuestions reads the stored btw questions of the task: the list, the btw entry of the actions and the answer tabs.
	// Optional: nil shows no list and the entry only when the runtime answers btw.
	BtwQuestions BtwQuestionsReader
	// BtwAsk asks the btw questions of the ask box of the list. Optional: nil shows the list without the box.
	BtwAsk BtwAsker
	// JiraPanel is the Jira panel of a task and whether the strip offers its tab. Optional: nil hides the Jira tab.
	JiraPanel JiraPanels
	// Terminal tells the terminal session of a task, and TerminalView renders its xterm. Both are optional: without them
	// every task shows its chat, whatever its view mode.
	Terminal     TerminalSessions
	TerminalView TerminalViewRenderer
}

// DetailHandlers serves the detail tab of a task and its actions.
type DetailHandlers struct {
	uc  DetailUseCases
	now func() time.Time
}

// NewDetailHandlers builds the handlers over the use cases. now is the clock the stage of the task is read at.
func NewDetailHandlers(uc DetailUseCases, now func() time.Time) *DetailHandlers {
	return &DetailHandlers{uc: uc, now: now}
}

// Tabs returns the dock routes of the detail page and of its files. The module registers them before the not-migrated
// catch-all of /tasks/{rest...}, so these addresses leave the Rust version; diff and terminal still fall through.
func (h *DetailHandlers) Tabs() []dock.Route {
	return append([]dock.Route{
		{
			Name:    TaskDetailRouteName,
			Pattern: "/tasks/{id}",
			Icon:    "●",
			Title: func(ctx context.Context, params dock.Params) string {
				return h.title(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.detailTab(ctx, params["id"])
			},
		},
	}, append(append(h.fileRoutes(), h.subagentRoutes()...), h.btwQuestionRoutes()...)...)
}

// Mount registers the htmx endpoints of the detail page. Start, abort, resume, finish and discard answer the page;
// reset and delete end it, so they answer the tab-closing element (see leaveAction). The transcript answers its body
// again each time the task stream reports an event.
func (h *DetailHandlers) Mount(r chi.Router) {
	r.Post("/tasks/{id}/start", h.startTask)
	r.Post("/tasks/{id}/related-projects", h.setRelatedProjects)
	r.Post("/tasks/{id}/hooks/{assignmentId}/skip", h.setHookSkipped)
	r.Post("/tasks/{id}/abort", h.abortTask)
	r.Post("/tasks/{id}/resume", h.resumeTask)
	r.Post("/tasks/{id}/new-session", h.newSession)
	r.Get("/tasks/{id}/finish/preview", h.finishPreview)
	r.Post("/tasks/{id}/finish", h.finishTask)
	r.Post("/tasks/{id}/discard", h.discardTask)
	r.Post("/tasks/{id}/merge", h.mergeTask)
	r.Post("/tasks/{id}/reset", h.resetTask)
	r.Post("/tasks/{id}/delete", h.deleteTask)
	r.Get("/tasks/{id}/transcript", h.transcript)
	r.Get("/tasks/{id}/agent-area", h.agentArea)
	r.Get("/tasks/{id}/status", h.taskStatus)
	r.Get("/tasks/{id}/actions", h.taskActions)
	r.Get("/tasks/{id}/subagents-body", h.subagents)
	r.Get("/tasks/{id}/subagent-log/{sid}", h.subagentLog)
	r.Get("/tasks/{id}/questions-body", h.btwQuestionsBody)
	r.Get("/tasks/{id}/btw-entry", h.btwEntry)
	r.Get("/tasks/{id}/question-body/{qid}", h.btwQuestionBody)
	r.Post("/tasks/{id}/questions-ask", h.askBtwQuestion)
	r.Get("/tasks/{id}/tabs/{tab}", h.tab)
	r.Get("/tasks/{id}/changes/{sub}", h.changesSub)
}

// title is the tab title: the title of the task, or the plain name when the task cannot be read.
func (h *DetailHandlers) title(ctx context.Context, rawID string) string {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return components.DetailTitle(ctx)
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil || task.Title == "" {
		return components.DetailTitle(ctx)
	}
	return task.Title
}

// detailTab renders the detail page of a task. An address that is not a task identifier shows the error; a task
// that no longer exists shows that it is gone, with a link back to the board.
func (h *DetailHandlers) detailTab(ctx context.Context, rawID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if errors.Is(err, werrors.NotFound("")) {
		return components.TaskGone()
	}
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	return h.detailPage(ctx, newScope(), task, "")
}

// page builds the view of a task: the task as it is now, its transcript, its images and the notice of the action that
// asked for it. A failed read of the transcript or of the images is shown in their place, and the rest of the page
// still renders.
func (h *DetailHandlers) page(ctx context.Context, scope string, task models.Task, notice string) state.TaskDetailView {
	// The page shows and offers what the task is launched with, so a task that follows the default takes its current value.
	if h.uc.ViewModes != nil {
		task.ViewMode = h.uc.ViewModes.EffectiveViewMode(ctx, task)
	}
	view := state.TaskDetailView{Scope: scope, Task: dto.TaskFromDomain(task, h.now()), Notice: notice, CanMessage: task.Status.AcceptsMessages(), ResultPending: task.AwaitsResultSync()}
	view.CanBtw = h.canBtw(task)
	if view.CanBtw {
		view.Btw = h.btwView(ctx, task.ID)
	}
	view.BtwList = h.btwListSummary(ctx, task.ID, h.btwListCanOffer(task))
	transcript, transcriptErr := h.loadTranscript(ctx, task.ID)
	if transcriptErr != nil {
		view.TranscriptError = transcriptErr.Error()
	} else {
		view.Transcript = transcript
	}
	view.WorkspaceName, view.WorkspaceColor = h.workspaceName(ctx, task)
	view.RelatedProjects = h.relatedChoices(ctx, task)
	view.InvolvedProjects = h.involvedProjects(ctx, task)
	preview := h.mergePreview(ctx, task)
	view.MergeCleanupOnly = preview.CleanupOnly
	view.MergeBranchDiffers = preview.BranchDiffers
	if h.uc.HookStrip != nil {
		strip := h.hookStrip(ctx, scope, task)
		if strip.Visible() {
			view.HookStrip = &strip
		}
	}
	view.MemoryPanel = h.memoryPanel(ctx, scope, task)
	h.fillAgentArea(&view, task)
	stored, err := h.uc.ListAttachments.Execute(ctx, task.ID)
	if err != nil {
		view.AttachmentsError = err.Error()
		return view
	}
	view.Attachments = make([]dto.TaskAttachmentDTO, 0, len(stored))
	for _, attachment := range stored {
		view.Attachments = append(view.Attachments, dto.TaskAttachmentFromDomain(task.ID.String(), attachment))
	}
	return view
}

// canBtw tells whether the runtime of the task answers btw questions: the same check the use case makes before it asks. A
// task on an irelay node offers none, because its fork would run on this PC.
func (h *DetailHandlers) canBtw(task models.Task) bool {
	if task.IsRemote() || h.uc.Capabilities == nil {
		return false
	}
	// A task that names no runtime is answered by the launch it recorded: its runtime is only the default it was launched with.
	if task.Agent.Runtime == nil {
		launches, ok := h.uc.Capabilities.(BtwLaunchReader)
		return ok && launches.BtwAvailable(task.ID)
	}
	return h.uc.Capabilities.RuntimeCapabilities(task.Agent.Runtime).Btw
}

// btwListCanOffer tells whether the btw entry is offered for the runtime alone. A task reset to backlog has no session, and
// its reset deleted its questions, so it offers no entry.
func (h *DetailHandlers) btwListCanOffer(task models.Task) bool {
	return h.canBtw(task) && task.Status != models.StatusBacklog
}

// btwView is the btw thread of a task as the page restores it: the empty view when there is none.
func (h *DetailHandlers) btwView(ctx context.Context, id models.TaskID) state.BtwThreadView {
	var thread models.BtwThread
	if h.uc.BtwThreads != nil {
		thread, _ = h.uc.BtwThreads.Snapshot(id) // no thread leaves the zero thread, the empty view
	}
	return btwThreadView(ctx, id, thread)
}

// workspaceName is the name and palette key of the workspace of a task, or empty when it cannot be read: the header then omits it.
func (h *DetailHandlers) workspaceName(ctx context.Context, task models.Task) (string, string) {
	if h.uc.Workspaces == nil {
		return "", ""
	}
	refs, err := h.uc.Workspaces.List(ctx)
	if err != nil {
		web.LogError(ctx, "could not list the workspaces for the task header", err, "task_id", task.ID.String())
		return "", ""
	}
	for _, ref := range refs {
		if ref.ID == task.WorkspaceID {
			return ref.Name, ref.Color
		}
	}
	return "", ""
}

// loadTranscript reads the history of a task and folds it into the transcript the page shows.
func (h *DetailHandlers) loadTranscript(ctx context.Context, id models.TaskID) (state.Transcript, error) {
	return foldHistory(ctx, h.uc.Events, id)
}

// foldHistory reads the history of a task and folds it into a transcript.
func foldHistory(ctx context.Context, history HistoryReader, id models.TaskID) (state.Transcript, error) {
	events, err := history.Execute(ctx, id, nil)
	if err != nil {
		return state.Transcript{}, fmt.Errorf("read the history of the task: %w", err)
	}
	mapped, err := dto.TranscriptEventsFromDomain(events)
	if err != nil {
		return state.Transcript{}, fmt.Errorf("map the history of the task: %w", err)
	}
	return state.FoldTranscript(mapped), nil
}

// transcript answers the body of the transcript of a task. A failed read is shown in its place.
func (h *DetailHandlers) transcript(w http.ResponseWriter, r *http.Request) {
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	transcript, err := h.loadTranscript(r.Context(), id)
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	web.Render(w, r, http.StatusOK, components.TranscriptBody(id.String(), transcript))
}

// startTask starts a backlog task from its detail.
func (h *DetailHandlers) startTask(w http.ResponseWriter, r *http.Request) {
	h.answerAction(w, r, func(ctx context.Context, id models.TaskID) error {
		_, err := h.uc.Start.Start(ctx, id)
		return err //nolint:wrapcheck // the domain error is user-visible and must stay identical
	})
}

// abortTask aborts the live agent of the task.
func (h *DetailHandlers) abortTask(w http.ResponseWriter, r *http.Request) {
	h.answerAction(w, r, h.uc.Abort.Execute)
}

// resumeTask resumes a stopped task.
func (h *DetailHandlers) resumeTask(w http.ResponseWriter, r *http.Request) {
	h.answerAction(w, r, h.uc.Resume.Execute)
}

// newSession restarts the agent of the task with a clean context.
func (h *DetailHandlers) newSession(w http.ResponseWriter, r *http.Request) {
	h.answerAction(w, r, h.uc.NewSession.Execute)
}

// finishTask closes the agent of the task and consolidates its changes for review. The processes the finish dialog
// checked are closed before the commit; with none checked, the finish closes nothing. A malformed selection is refused
// before anything runs.
func (h *DetailHandlers) finishTask(w http.ResponseWriter, r *http.Request) {
	h.answerAction(w, r, func(ctx context.Context, id models.TaskID) error {
		if err := r.ParseForm(); err != nil {
			return fmt.Errorf("read the finish form: %w", err)
		}
		selected, err := dto.DecodeFinishSelection(r.PostForm["process"])
		if err != nil {
			return err //nolint:wrapcheck // the selection error is user-visible and must stay identical
		}
		if len(selected) == 0 {
			return h.uc.Finish.Execute(ctx, id) //nolint:wrapcheck // the domain error is user-visible and must stay identical
		}
		outcome, err := h.uc.Finish.ExecuteClosing(ctx, id, selected)
		if err != nil {
			return err //nolint:wrapcheck // the domain error is user-visible and must stay identical
		}
		return finishNotice(outcome)
	})
}

// discardTask discards the task: its worktree and its branch go, and the tab closes without opening another.
func (h *DetailHandlers) discardTask(w http.ResponseWriter, r *http.Request) {
	h.leaveAction(w, r, h.uc.Discard.Execute)
}

// resetTask returns the task to backlog. The tab closes and nothing opens.
func (h *DetailHandlers) resetTask(w http.ResponseWriter, r *http.Request) {
	h.leaveAction(w, r, h.uc.Reset.Execute)
}

// mergeTask integrates the branch of the task into its base. The page answers with the outcome in its notice: the
// branch went in, or the files that clash. A refused merge keeps the page and shows why.
func (h *DetailHandlers) mergeTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	outcome, runErr := h.uc.Merge.Execute(ctx, id)
	web.Trigger(w, boardRefreshEvent)
	if runErr != nil {
		h.renderPage(w, r, scope, id, actionText(ctx, runErr))
		return
	}
	mapped := dto.MergeOutcomeFromDomain(outcome)
	h.renderPage(w, r, scope, id, components.MergeNotice(ctx, mapped.Conflict, mapped.Files))
}

// deleteTask deletes a backlog task from its detail. The tab closes and nothing opens.
func (h *DetailHandlers) deleteTask(w http.ResponseWriter, r *http.Request) {
	h.leaveAction(w, r, h.uc.Delete.Execute)
}

// answerAction runs an action of the task and answers the page of this instance with the notice of the action. The
// board refreshes either way, because an action may have moved the task across the board.
func (h *DetailHandlers) answerAction(w http.ResponseWriter, r *http.Request, run func(context.Context, models.TaskID) error) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	runErr := run(r.Context(), id)
	web.Trigger(w, boardRefreshEvent)
	h.renderPage(w, r, scope, id, actionText(r.Context(), runErr))
}

// leaveAction runs an action that ends the page of the task. A success closes the tab and opens nothing; a
// refused action keeps the tab and shows why in the result slot, where its button answers.
func (h *DetailHandlers) leaveAction(w http.ResponseWriter, r *http.Request, run func(context.Context, models.TaskID) error) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	if runErr := run(ctx, id); runErr != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(actionText(ctx, runErr)))
		return
	}
	web.Trigger(w, boardRefreshEvent)
	web.Render(w, r, http.StatusOK, components.TaskEditSaved())
}

// renderPage answers with the page of the task as it is now, carrying the notice of the action that asked for it.
func (h *DetailHandlers) renderPage(w http.ResponseWriter, r *http.Request, scope string, id models.TaskID, notice string) {
	task, err := h.uc.Get.Execute(r.Context(), id)
	if errors.Is(err, werrors.NotFound("")) {
		web.Render(w, r, http.StatusOK, components.TaskGone())
		return
	}
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	web.Render(w, r, http.StatusOK, h.detailPage(r.Context(), scope, task, notice))
}

// involvedProjects are the editable projects of a multi-project task: its own workspace first, then the extra ones in
// the stored order. A single-project task, a page without the use cases and a list that cannot be read give none, and
// the section stays hidden: the rest of the page still renders.
func (h *DetailHandlers) involvedProjects(ctx context.Context, task models.Task) []state.InvolvedProject {
	if h.uc.ListProjects == nil || h.uc.Workspaces == nil {
		return nil
	}
	extras, err := h.uc.ListProjects.Execute(ctx, task.ID)
	if err != nil {
		web.LogError(ctx, "could not list the projects of the task", err)
		return nil
	}
	if len(extras) == 0 {
		return nil
	}
	refs, err := h.uc.Workspaces.List(ctx)
	if err != nil {
		web.LogError(ctx, "could not list the workspaces for the projects of the task", err)
		return nil
	}
	known := make(map[string]models.WorkspaceRef, len(refs))
	for _, ref := range refs {
		known[ref.ID] = ref
	}
	projects := []state.InvolvedProject{{Name: known[task.WorkspaceID].Name, Branch: task.BaseBranch, Primary: true}}
	for _, extra := range extras {
		ref := known[extra.WorkspaceID]
		branch := strings.TrimSpace(extra.BaseBranch)
		if branch == "" {
			branch = ref.BaseBranch
		}
		projects = append(projects, state.InvolvedProject{Name: ref.Name, Branch: branch})
	}
	return projects
}

// relatedChoices are the rows of the related projects chooser of a task. A closed task, a page without the use cases
// and a list that cannot be read give none, and the section stays hidden: the rest of the page still renders.
func (h *DetailHandlers) relatedChoices(ctx context.Context, task models.Task) []state.RelatedProjectChoice {
	if h.uc.ListRelatedProjects == nil || h.uc.Workspaces == nil || task.Status.IsClosed() {
		return nil
	}
	refs, err := h.uc.Workspaces.List(ctx)
	if err != nil {
		web.LogError(ctx, "could not list the workspaces for the related projects", err)
		return nil
	}
	related, err := h.uc.ListRelatedProjects.Execute(ctx, task.ID)
	if err != nil {
		web.LogError(ctx, "could not list the related projects of the task", err)
		return nil
	}
	options := make([]dto.WorkspaceOptionDTO, 0, len(refs))
	for _, ref := range refs {
		options = append(options, dto.WorkspaceOptionDTO{ID: ref.ID, Name: ref.Name, Path: ref.Path, BaseBranch: ref.BaseBranch, Color: ref.Color})
	}
	return state.RelatedProjectChoices(options, task.WorkspaceID, workspaceIDs(related))
}

// setRelatedProjects stores the related projects the form checks and answers the page. An empty form clears them. A
// refusal is shown in the notice of the page, which keeps the stored list.
func (h *DetailHandlers) setRelatedProjects(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	if h.uc.SetRelatedProjects == nil {
		web.Render(w, r, http.StatusNotFound, shared.ErrorText("related projects are not available"))
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderPage(w, r, scope, id, err.Error())
		return
	}
	_, runErr := h.uc.SetRelatedProjects.Execute(r.Context(), id, r.PostForm["related_project_id"])
	h.renderPage(w, r, scope, id, errorText(runErr))
}

// mergePreview tells what the merge action of the task will do: only remove its worktree because its merge request
// exists, and whether commits of the branch are then left out. A failed read keeps the merge label: the action itself
// reports the real problem.
func (h *DetailHandlers) mergePreview(ctx context.Context, task models.Task) application.MergePreviewResult {
	if h.uc.MergePreview == nil || !task.Status.CanMerge() {
		return application.MergePreviewResult{}
	}
	preview, err := h.uc.MergePreview.Execute(ctx, task.ID)
	if err != nil {
		slog.Warn("could not preview the merge of the task", "task_id", task.ID.String(), "error", err)
		return application.MergePreviewResult{}
	}
	return preview
}
