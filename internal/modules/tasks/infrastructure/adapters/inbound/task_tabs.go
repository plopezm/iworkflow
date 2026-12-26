//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Dock route names of the files of a task: the tree, and one of its files.
const (
	TaskFilesRouteName = "task_files"
	TaskFileRouteName  = "task_file"
)

// msgTaskFilesTitle names the Files dock tab of a task, copied from the Rust app (TITLE_FILES).
var msgTaskFilesTitle = i18n.Msg{En: "Files", Es: "Archivos", Zh: "文件", De: "Dateien", Fr: "Fichiers"}

// msgTaskUnavailable answers a tab whose task cannot be read. The read error is logged, not shown: its text is internal.
var msgTaskUnavailable = i18n.Msg{
	En: "The task could not be read.",
	Es: "No se pudo leer la tarea.",
	Zh: "无法读取任务。",
	De: "Die Aufgabe konnte nicht gelesen werden.",
	Fr: "La tâche n’a pas pu être lue.",
}

// msgPanelsUnavailable answers a tab whose project views were not injected. It is a wiring fault, not a user error.
var msgPanelsUnavailable = i18n.Msg{
	En: "The task files are not available.",
	Es: "Los ficheros de la tarea no están disponibles.",
	Zh: "任务文件暂不可用。",
	De: "Die Dateien der Aufgabe sind nicht verfügbar.",
	Fr: "Les fichiers de la tâche ne sont pas disponibles.",
}

// ProjectPanels are the project views and panels a task embeds: its file tree, the tree without its page, its changes,
// one of its files and its merge request panel. The composition root injects them, so tasks never imports project_tree
// or code_hosting.
type ProjectPanels interface {
	RenderTree(ctx context.Context, rawScope string) templ.Component
	TreePanel(ctx context.Context, rawScope string) templ.Component
	ChangesPanel(ctx context.Context, rawScope string) templ.Component
	RenderFile(ctx context.Context, rawScope string, file string) templ.Component
	MergeRequestPanel(ctx context.Context, taskID string) templ.Component
}

// JiraPanels is the Jira panel of a task. Visible tells whether the strip offers the Jira tab, which needs a Jira
// connection; the body is the panel itself, read when it renders. The composition root injects it, so tasks never
// imports jira.
type JiraPanels interface {
	Panel(ctx context.Context, taskID string) (bool, templ.Component)
}

// jiraTab tells whether the strip offers the Jira tab of a task and gives its body. Without a Jira panel the tab is not
// offered.
func (h *DetailHandlers) jiraTab(ctx context.Context, id models.TaskID) (bool, templ.Component) {
	if h.uc.JiraPanel == nil {
		return false, nil
	}
	return h.uc.JiraPanel.Panel(ctx, id.String())
}

// fileRoutes are the dock routes of the files of a task. A file tab takes the name of its file.
func (h *DetailHandlers) fileRoutes() []dock.Route {
	return []dock.Route{
		{
			Name:    TaskFilesRouteName,
			Pattern: "/tasks/{id}/files",
			Icon:    "▤",
			Title: func(ctx context.Context, _ dock.Params) string {
				return msgTaskFilesTitle.T(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.filesTab(ctx, params["id"])
			},
		},
		{
			Name:    TaskFileRouteName,
			Pattern: "/tasks/{id}/files/{path...}",
			Icon:    "◫",
			Title: func(_ context.Context, params dock.Params) string {
				return path.Base(params["path"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.fileTab(ctx, params["id"], params["path"])
			},
		},
	}
}

// filesTab is the page of the file tree of a task: the Files dock tab.
func (h *DetailHandlers) filesTab(ctx context.Context, rawID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	if h.uc.Panels == nil {
		return shared.ErrorText(msgPanelsUnavailable.T(ctx))
	}
	return h.uc.Panels.RenderTree(ctx, state.TaskPanelScope(id.String()))
}

// fileTab is the page of one file of a task, opened from its tree or its changes.
func (h *DetailHandlers) fileTab(ctx context.Context, rawID string, file string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	if h.uc.Panels == nil {
		return shared.ErrorText(msgPanelsUnavailable.T(ctx))
	}
	return h.uc.Panels.RenderFile(ctx, state.TaskPanelScope(id.String()), file)
}

// detailPage is the detail page of a task on its Acciones tab: the header, the tabs and the transcript.
func (h *DetailHandlers) detailPage(ctx context.Context, scope string, task models.Task, notice string) templ.Component {
	view := h.page(ctx, scope, task, notice)
	jiraVisible, _ := h.jiraTab(ctx, task.ID)
	tabs := state.TaskTabs{Scope: scope, TaskID: task.ID.String(), Active: state.TaskTabActions, JiraVisible: jiraVisible}
	var filesBody, changesBody, codeHostBody templ.Component
	if h.uc.Panels != nil {
		filesBody = h.tabBody(ctx, scope, task, state.TaskTabFiles)
		changesBody = h.tabBody(ctx, scope, task, state.TaskTabChanges)
		codeHostBody = h.tabBody(ctx, scope, task, state.TaskTabCodeHost)
	}
	return pages.TaskDetailPage(view, tabs,
		components.TaskActionsBody(view),
		filesBody,
		changesBody,
		codeHostBody,
		nil,
		h.terminalBody(ctx, view),
	)
}

// tab answers the region of the tabs of a task with one tab active: the strip and the body of that tab. A tab the strip
// does not show is not found; a task that no longer exists says so.
func (h *DetailHandlers) tab(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tab, ok := state.ParseTaskTab(chi.URLParam(r, "tab"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	jiraVisible, jiraPanel := h.jiraTab(ctx, id)
	if tab == state.TaskTabJira && !jiraVisible {
		http.NotFound(w, r)
		return
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if errors.Is(err, werrors.NotFound("")) {
		web.Render(w, r, http.StatusOK, components.TaskGone())
		return
	}
	if err != nil {
		slog.Error("could not read the task of a tab", "task", id.String(), "error", err)
		web.Render(w, r, http.StatusOK, shared.ErrorText(msgTaskUnavailable.T(ctx)))
		return
	}
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	tabs := state.TaskTabs{Scope: scope, TaskID: id.String(), Active: tab, JiraVisible: jiraVisible}
	// Only the body of the tab this answer serves is built. The other panes are not carried: the browser keeps their DOM
	// (see TaskTabRegion), and the Jira body stays lazy.
	var actionsBody, filesBody, changesBody, codeHostBody, jiraBody templ.Component
	switch tab {
	case state.TaskTabActions:
		actionsBody = h.tabBody(ctx, scope, task, state.TaskTabActions)
	case state.TaskTabFiles:
		filesBody = h.tabBody(ctx, scope, task, state.TaskTabFiles)
	case state.TaskTabChanges:
		changesBody = h.tabBody(ctx, scope, task, state.TaskTabChanges)
	case state.TaskTabCodeHost:
		codeHostBody = h.tabBody(ctx, scope, task, state.TaskTabCodeHost)
	case state.TaskTabJira:
		jiraBody = jiraPanel
	}
	web.Render(w, r, http.StatusOK, components.TaskTabRegion(
		tabs,
		actionsBody,
		filesBody,
		changesBody,
		codeHostBody,
		jiraBody,
	))
}

// tabBody is the body of one tab of a task. Files and changes are the project views of the worktree of the task.
func (h *DetailHandlers) tabBody(ctx context.Context, scope string, task models.Task, tab string) templ.Component {
	if tab == state.TaskTabActions {
		return components.TaskActionsBody(h.page(ctx, scope, task, ""))
	}
	if h.uc.Panels == nil {
		return shared.ErrorText(msgPanelsUnavailable.T(ctx))
	}
	if tab == state.TaskTabCodeHost {
		return h.uc.Panels.MergeRequestPanel(ctx, task.ID.String())
	}
	wire := state.TaskPanelScope(task.ID.String())
	if tab == state.TaskTabChanges {
		return h.changesRegion(ctx, scope, task, state.ChangesSubUncommitted)
	}
	return h.uc.Panels.TreePanel(ctx, wire)
}

// changesSub answers the region of the Changes tab with one sub-tab active. A sub-tab the strip does not show is not
// found; a task that no longer exists says so.
func (h *DetailHandlers) changesSub(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, ok := state.ParseChangesSub(chi.URLParam(r, "sub"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if errors.Is(err, werrors.NotFound("")) {
		web.Render(w, r, http.StatusOK, components.TaskGone())
		return
	}
	if err != nil {
		slog.Error("could not read the task of a changes sub-tab", "task", id.String(), "error", err)
		web.Render(w, r, http.StatusOK, shared.ErrorText(msgTaskUnavailable.T(ctx)))
		return
	}
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	web.Render(w, r, http.StatusOK, h.changesRegion(ctx, scope, task, sub))
}

// changesRegion is the Changes tab of a task with one sub-tab active: the uncommitted changes of its worktree, or the
// commits of its branch against its base.
func (h *DetailHandlers) changesRegion(ctx context.Context, scope string, task models.Task, sub string) templ.Component {
	changes := state.TaskChanges{Scope: scope, TaskID: task.ID.String(), Active: sub}
	if sub == state.ChangesSubCommitted {
		return components.TaskChangesRegion(changes, components.CommittedChangesBody(h.committedChanges(ctx, task.ID)))
	}
	return components.TaskChangesRegion(changes, h.uc.Panels.ChangesPanel(ctx, state.TaskPanelScope(task.ID.String())))
}

// committedChanges reads the commits of a task against its base. A failed read is shown in place of the list; its
// text is internal, so it is logged and not shown.
func (h *DetailHandlers) committedChanges(ctx context.Context, id models.TaskID) state.CommittedChanges {
	if h.uc.CommittedDiff == nil {
		return state.CommittedChanges{TaskID: id.String(), Failure: msgDiffUnavailable.T(ctx)}
	}
	diff, err := h.uc.CommittedDiff.Execute(ctx, id)
	if err != nil {
		return state.CommittedChanges{TaskID: id.String(), Failure: diffFailureText(ctx, id, err)}
	}
	return state.NewCommittedChanges(id.String(), diff.Commits, diff.Patch, diff.Truncated)
}
