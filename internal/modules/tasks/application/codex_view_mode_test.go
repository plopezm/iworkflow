package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A codex task runs in its terminal whatever mode it was given or the user's default is: codex has no chat yet, so the chat
// is never the mode the screen or the launch shows for it.
func TestCodexTasksAreShownInTheirTerminalWhateverTheirMode(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeChat})
	codex, err := models.ParseRuntimeID("codex")
	require.NoError(t, err)

	ownChat := models.Task{Agent: models.TaskAgentOptions{Runtime: &codex}, ViewMode: models.AgentViewModeChat}
	followsDefault := models.Task{Agent: models.TaskAgentOptions{Runtime: &codex}}

	assert.Equal(t, models.AgentViewModeTerminal, lifecycle.EffectiveViewMode(context.Background(), ownChat))
	assert.Equal(t, models.AgentViewModeTerminal, lifecycle.EffectiveViewMode(context.Background(), followsDefault))
}

// Other runtimes keep their own mode.
func TestOtherRuntimesKeepTheirChatMode(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	pi, err := models.ParseRuntimeID("pi")
	require.NoError(t, err)

	task := models.Task{Agent: models.TaskAgentOptions{Runtime: &pi}, ViewMode: models.AgentViewModeChat}

	assert.Equal(t, models.AgentViewModeChat, lifecycle.EffectiveViewMode(context.Background(), task))
}
