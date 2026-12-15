//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/a-h/templ"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// SubagentsReader lists the subagents a task reports. *application.GetTaskSubagents satisfies it.
type SubagentsReader interface {
	Execute(ctx context.Context, id models.TaskID) ([]models.SubagentTask, error)
}

// subagents answers the content of the team tab again, each time the task stream reports an event.
func (h *DetailHandlers) subagents(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	web.Render(w, r, http.StatusOK, h.subagentsBody(r.Context(), scope, chi.URLParam(r, "id")))
}

// subagentsBody is the team of a task: its totals and its cards. A failed read is shown in its place.
func (h *DetailHandlers) subagentsBody(ctx context.Context, scope string, rawID string) templ.Component {
	id, subagents, err := h.subagentList(ctx, rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	return components.SubagentsBody(state.NewSubagentsView(scope, id.String(), subagents))
}

// subagentLog answers the content of the tab of one subagent again, each time the task stream reports an event.
func (h *DetailHandlers) subagentLog(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	web.Render(w, r, http.StatusOK, h.subagentLogBody(r.Context(), scope, chi.URLParam(r, "id"), chi.URLParam(r, "sid")))
}

// subagentRoutes are the dock routes of the subagents of a task: the team tab, and one tab per subagent, with its info on top and its log
// below. The tab takes the name of its subagent.
func (h *DetailHandlers) subagentRoutes() []dock.Route {
	return []dock.Route{{
		Name:    TaskSubagentsRouteName,
		Pattern: state.SubagentsTabPattern,
		Icon:    "◈",
		Title: func(ctx context.Context, _ dock.Params) string {
			return components.SubagentsTabTitle(ctx)
		},
		Render: func(ctx context.Context, params dock.Params) templ.Component {
			return h.subagentsBody(ctx, newScope(), params["id"])
		},
	}, {
		Name:    TaskSubagentRouteName,
		Pattern: state.SubagentTabPattern,
		Icon:    "◈",
		Title: func(ctx context.Context, params dock.Params) string {
			return h.subagentTitle(ctx, params["id"], params["subagent"])
		},
		Render: func(ctx context.Context, params dock.Params) templ.Component {
			return h.subagentLogBody(ctx, newScope(), params["id"], params["subagent"])
		},
	}}
}

// TaskSubagentsRouteName is the dock route name of the team tab of a task.
const TaskSubagentsRouteName = "task_subagents"

// TaskSubagentRouteName is the dock route name of the tab of a subagent.
const TaskSubagentRouteName = "task_subagent"

// subagentList reads the subagents of a task as views.
func (h *DetailHandlers) subagentList(ctx context.Context, rawID string) (models.TaskID, []dto.SubagentDTO, error) {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return id, nil, err //nolint:wrapcheck // the parse error is the text shown
	}
	if h.uc.Subagents == nil {
		return id, nil, nil
	}
	list, err := h.uc.Subagents.Execute(ctx, id)
	if err != nil {
		return id, nil, err //nolint:wrapcheck // the read error is the text shown in place
	}
	subagents := make([]dto.SubagentDTO, 0, len(list))
	for _, subagent := range list {
		subagents = append(subagents, dto.SubagentFromDomain(subagent))
	}
	return id, subagents, nil
}

// subagentLogBody is the info and the log of one subagent. A failed read is shown in its place.
func (h *DetailHandlers) subagentLogBody(ctx context.Context, scope string, rawID string, subagentID string) templ.Component {
	id, subagents, err := h.subagentList(ctx, rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	return components.SubagentLogBody(state.NewSubagentLogView(scope, id.String(), subagents, subagentID))
}

// subagentTitle is the tab title: the agent and label of the subagent, or the plain name when it cannot be read.
func (h *DetailHandlers) subagentTitle(ctx context.Context, rawID string, subagentID string) string {
	_, subagents, err := h.subagentList(ctx, rawID)
	if err != nil {
		return components.SubagentFallbackTitle(ctx)
	}
	view := state.NewSubagentLogView("", rawID, subagents, subagentID)
	if !view.Found {
		return components.SubagentFallbackTitle(ctx)
	}
	return components.SubagentTabTitle(view.Subagent)
}
