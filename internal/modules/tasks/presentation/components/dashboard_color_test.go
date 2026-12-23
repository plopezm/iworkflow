package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestDashboardCardOfAColoredWorkspaceGetsARailAndADotNotAChip(t *testing.T) {
	t.Parallel()

	item := state.DashboardTaskItem{Task: dto.TaskDTO{ID: "t1"}, WorkspaceName: "iWorkflow", WorkspaceColor: "blue"}
	html := renderComponent(t, i18n.Es, components.DashboardTaskCard(item, "s"))

	assert.Contains(t, html, "ws-rail ws-blue")
	assert.Contains(t, html, `<span class="ws-dot"`)
	assert.NotContains(t, html, "ws-badge")
}

func TestDashboardCardOfAnUncoloredWorkspaceHasNoRail(t *testing.T) {
	t.Parallel()

	item := state.DashboardTaskItem{Task: dto.TaskDTO{ID: "t1"}, WorkspaceName: "iWorkflow"}
	html := renderComponent(t, i18n.Es, components.DashboardTaskCard(item, "s"))

	assert.NotContains(t, html, "ws-rail")
	assert.NotContains(t, html, "ws-dot")
}

func TestDashboardCardOfACustomColorCarriesTheColorVariable(t *testing.T) {
	t.Parallel()

	item := state.DashboardTaskItem{Task: dto.TaskDTO{ID: "t1"}, WorkspaceName: "iWorkflow", WorkspaceColor: "#1a2b3c"}
	html := renderComponent(t, i18n.Es, components.DashboardTaskCard(item, "s"))

	assert.Contains(t, html, "ws-rail ws-custom")
	assert.Contains(t, html, "--ws:#1a2b3c;")
}

func TestDashboardListsThreeColumnsInMobileOrderAndReordersThemOnWideScreens(t *testing.T) {
	t.Parallel()

	view := state.BuildDashboard(
		[]dto.WorkspaceOptionDTO{{ID: "w1", Name: "alpha"}},
		[]dto.TaskDTO{
			{ID: "a", WorkspaceID: "w1", Title: "needs-you", Stage: state.StageAttention},
			{ID: "b", WorkspaceID: "w1", Title: "busy", Stage: state.StageWorking},
			{ID: "c", WorkspaceID: "w1", Title: "todo", Stage: state.StageBacklog},
		},
	)
	view.Scope = "s"
	html := renderComponent(t, i18n.Es, components.Dashboard(view))

	attention := strings.Index(html, `data-section="attention"`)
	running := strings.Index(html, `data-section="running"`)
	pending := strings.Index(html, `data-section="pending"`)
	assert.True(t, attention >= 0 && attention < running && running < pending, "mobile order: attention, running, pending")
	assert.Contains(t, html, "lg:grid-cols-3")
	assert.Regexp(t, `lg:order-3[^>]*data-section="attention"`, html)
	assert.Regexp(t, `lg:order-2[^>]*data-section="running"`, html)
	assert.Regexp(t, `lg:order-1[^>]*data-section="pending"`, html)
	assert.Contains(t, html, "Necesitan atención")
}
