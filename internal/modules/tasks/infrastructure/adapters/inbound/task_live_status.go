package inbound

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// taskStatus answers the status badge of a task as it is stored now. A terminal task asks for it each time the page
// stream reports an event of the task. A failed read answers nothing, so the badge keeps the last status it showed.
func (h *DetailHandlers) taskStatus(w http.ResponseWriter, r *http.Request) {
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	task, err := h.uc.Get.Execute(r.Context(), id)
	if err != nil {
		slog.Warn("could not read the status of the task", "task_id", id.String(), "error", err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	web.Render(w, r, http.StatusOK, components.TaskStatusSlot(dto.TaskFromDomain(task, h.now()).Status, task.AwaitsResultSync())) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// taskActions answers the actions of a task as they are now, built from the same page view the detail page uses. A
// failed read answers nothing, so the actions keep the last state they showed.
func (h *DetailHandlers) taskActions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil {
		slog.Warn("could not read the actions of the task", "task_id", id.String(), "error", err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	view := h.page(ctx, scope, task, "")
	web.Render(w, r, http.StatusOK, components.TaskActions(view)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}
