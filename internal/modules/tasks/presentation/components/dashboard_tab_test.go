package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// A task that needs attention is listed in the Tareas tab, so the tab counts it and, when it is the only task that is not in
// the graph, the board opens on the list. Before, the count and the choice left it out: the card was in the page but hidden
// behind the graph, and the tab said "Tareas (0)".
func TestDashboardCountsAndOpensOnTheListWhenItsOnlyTaskNeedsAttention(t *testing.T) {
	t.Parallel()
	workspaces := []dto.WorkspaceOptionDTO{{ID: "w1", Name: "alpha"}}
	tasks := []dto.TaskDTO{{ID: "c", WorkspaceID: "w1", Title: "c", Stage: state.StageAttention}}

	html := renderIn(t, i18n.Es, components.Dashboard(state.BuildDashboard(workspaces, tasks)))

	assert.Contains(t, html, "Tareas (1)")
	assert.Contains(t, html, `data-tab="loose"`, "the list is the default tab when the graph has no task and a task is listed")
}
