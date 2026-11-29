package inbound

import (
	"context"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// TerminalSessions tells the terminal session of a task: the one its agent runs in, live or ended, until the agent is
// closed. The composition root implements it over the terminal module, so tasks never imports it.
type TerminalSessions interface {
	SessionOf(taskID models.TaskID) (string, bool)
}

// TerminalViewRenderer renders the xterm of a terminal session. The composition root injects the component of the
// terminal module, so tasks never imports it.
type TerminalViewRenderer func(sessionID string) templ.Component

// ViewModeResolver gives the view mode a task is shown with: its own choice, or the default agent mode of the user.
type ViewModeResolver interface {
	EffectiveViewMode(ctx context.Context, task models.Task) models.AgentViewMode
}

// fillAgentArea sets the view mode of the task and, for a terminal task, its terminal session. A terminal task
// without a session is starting while its task is starting: the area then shows the placeholder that refreshes
// itself. Without a terminal port or a renderer, no session is shown and every task keeps its chat.
func (h *DetailHandlers) fillAgentArea(view *state.TaskDetailView, task models.Task) {
	view.ViewMode = string(task.ViewMode)
	view.TerminalSessionID = ""
	view.TerminalStarting = false
	if task.ViewMode != models.AgentViewModeTerminal || h.uc.Terminal == nil || h.uc.TerminalView == nil {
		return
	}
	if id, ok := h.uc.Terminal.SessionOf(task.ID); ok {
		view.TerminalSessionID = id
		return
	}
	view.TerminalStarting = task.Status == models.StatusStarting
}

// terminalBody is the xterm of the agent of the view, or nothing when the view shows no terminal.
func (h *DetailHandlers) terminalBody(_ context.Context, view state.TaskDetailView) templ.Component {
	if view.TerminalSessionID == "" || h.uc.TerminalView == nil {
		return nil
	}
	return h.uc.TerminalView(view.TerminalSessionID)
}

// agentArea answers the agent area of a task in the scope of the query. Only the placeholder of a starting terminal asks
// for it, every second, and it stops asking once the area shows the terminal or the chat.
func (h *DetailHandlers) agentArea(w http.ResponseWriter, r *http.Request) {
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	task, err := h.uc.Get.Execute(r.Context(), id)
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	scope := r.URL.Query().Get("scope")
	if !state.ValidAgentAreaScope(scope) {
		scope = newScope()
	}
	view := h.page(r.Context(), scope, task, "")
	web.Render(w, r, http.StatusOK, components.AgentArea(view, h.terminalBody(r.Context(), view))) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}
