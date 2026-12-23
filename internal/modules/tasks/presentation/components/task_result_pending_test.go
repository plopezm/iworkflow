package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The status of a task that awaits its result sync shows the "pending sync" label next to the status; a task without a
// pending result shows only its status.
func TestTaskStatusSlotShowsThePendingSyncLabelOnlyWhileResultPending(t *testing.T) {
	t.Parallel()

	pending := renderComponent(t, i18n.En, components.TaskStatusSlot("awaiting_review", true))
	assert.Contains(t, pending, "Awaiting review")
	assert.Contains(t, pending, "Pending sync")

	plain := renderComponent(t, i18n.En, components.TaskStatusSlot("awaiting_review", false))
	assert.Contains(t, plain, "Awaiting review")
	assert.NotContains(t, plain, "Pending sync")
}

func TestTaskStatusSlotLabelsThePendingSyncInSpanish(t *testing.T) {
	t.Parallel()

	out := renderComponent(t, i18n.Es, components.TaskStatusSlot("awaiting_review", true))
	assert.Contains(t, out, "Pendiente de sincronizar")
}

// The header of a task page passes the pending state of its view to the status slot.
func TestTaskHeaderShowsThePendingSyncOfItsView(t *testing.T) {
	t.Parallel()

	view := state.TaskDetailView{Task: dto.TaskDTO{ID: "task-1", Title: "remota", Status: "awaiting_review"}, ResultPending: true}
	assert.Contains(t, renderComponent(t, i18n.En, components.TaskHeader(view)), "Pending sync")

	view.ResultPending = false
	assert.NotContains(t, renderComponent(t, i18n.En, components.TaskHeader(view)), "Pending sync")
}
