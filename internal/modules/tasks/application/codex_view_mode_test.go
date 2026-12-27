package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A codex task has no forced view mode: it is shown in the mode it was given, like the tasks of the other agents, so the
// chat of codex is offered wherever the terminal is.
func TestCodexTasksKeepTheirOwnViewMode(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeChat})
	codex, err := models.ParseRuntimeID("codex")
	require.NoError(t, err)

	ownChat := models.Task{Agent: models.TaskAgentOptions{Runtime: &codex}, ViewMode: models.AgentViewModeChat}
	ownTerminal := models.Task{Agent: models.TaskAgentOptions{Runtime: &codex}, ViewMode: models.AgentViewModeTerminal}
	followsDefault := models.Task{Agent: models.TaskAgentOptions{Runtime: &codex}}

	assert.Equal(t, models.AgentViewModeChat, lifecycle.EffectiveViewMode(context.Background(), ownChat))
	assert.Equal(t, models.AgentViewModeTerminal, lifecycle.EffectiveViewMode(context.Background(), ownTerminal))
	assert.Equal(t, models.AgentViewModeChat, lifecycle.EffectiveViewMode(context.Background(), followsDefault))
}

// A codex task without a mode of its own follows the user's default, as the tasks of the other agents do.
func TestCodexTasksFollowTheDefaultViewMode(t *testing.T) {
	t.Parallel()
	codex, err := models.ParseRuntimeID("codex")
	require.NoError(t, err)
	task := models.Task{Agent: models.TaskAgentOptions{Runtime: &codex}}

	for _, mode := range []models.AgentViewMode{models.AgentViewModeChat, models.AgentViewModeTerminal} {
		lifecycle, _ := newLifecycle(newFakeRepository())
		lifecycle.WithViewModes(&fakeViewModes{mode: mode})

		assert.Equal(t, mode, lifecycle.EffectiveViewMode(context.Background(), task), string(mode))
	}
}
