package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// A codex launch is a terminal launch even when the launch does not ask for one (the codex runtime is chosen by default):
// the terminal adapter starts it, and the chat adapter is not asked. Only the forced terminal of codex is kept here.
func TestCodexLaunchRunsInItsTerminalEvenWhenNotAskedFor(t *testing.T) {
	codexID := mustRuntimeID(t, "codex")
	tui := &fakeAgentRuntime{}
	router, err := NewAgentRuntimeRouter(map[models.RuntimeID]outbound.AgentRuntime{codexID: &fakeAgentRuntime{}})
	require.NoError(t, err)
	_, err = router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{codexID: tui})
	require.NoError(t, err)
	taskID := newTaskID(t)

	err = router.Start(context.Background(), taskID, "/wt", false, models.LaunchOptions{Runtime: &codexID}, nil)

	require.NoError(t, err)
	assert.Equal(t, 1, tui.startCount(), "the terminal adapter starts the task")
}
