package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/codex"
)

// A codex launch is a terminal launch even when the launch does not ask for one (the codex runtime is chosen by default):
// codex has no chat, so the chat adapter must never start a task of it.
func TestCodexLaunchRunsInItsTerminalEvenWhenNotAskedFor(t *testing.T) {
	codexID := mustRuntimeID(t, "codex")
	tui := &fakeAgentRuntime{}
	router, err := NewAgentRuntimeRouter(map[models.RuntimeID]outbound.AgentRuntime{codexID: codex.NewChatUnavailable()})
	require.NoError(t, err)
	_, err = router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{codexID: tui})
	require.NoError(t, err)
	taskID := newTaskID(t)

	err = router.Start(context.Background(), taskID, "/wt", false, models.LaunchOptions{Runtime: &codexID}, nil)

	require.NoError(t, err)
	assert.Equal(t, 1, tui.startCount(), "the terminal adapter starts the task")
}
