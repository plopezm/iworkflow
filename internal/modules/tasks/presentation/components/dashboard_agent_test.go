package components_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestDashboardCardShowsTheAgentChipOnlyWhenTheAgentIsKnown(t *testing.T) {
	render := func(agent string) string {
		var out strings.Builder
		item := state.DashboardTaskItem{Task: dto.TaskDTO{ID: "t1", Stage: state.StageWorking}, Agent: agent}
		require.NoError(t, components.DashboardTaskCard(item, "s").Render(context.Background(), &out))
		return out.String()
	}

	assert.Regexp(t, `data-agent-chip[^>]*>claude</span>`, render("claude"))
	assert.NotContains(t, render(""), "data-agent-chip")
}
