package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// A codex launch without the terminal flag runs its chat, and one with it runs the terminal: the router does not force
// the terminal for codex any more.
func TestCodexLaunchRunsItsChatUnlessItAsksForTheTerminal(t *testing.T) {
	codexID := mustRuntimeID(t, "codex")
	chat := &fakeAgentRuntime{}
	tui := &fakeAgentRuntime{}
	router, err := NewAgentRuntimeRouter(map[models.RuntimeID]outbound.AgentRuntime{codexID: chat})
	require.NoError(t, err)
	_, err = router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{codexID: tui})
	require.NoError(t, err)

	err = router.Start(context.Background(), newTaskID(t), "/wt", false, models.LaunchOptions{Runtime: &codexID}, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, chat.startCount(), "the chat adapter starts a chat task")
	assert.Equal(t, 0, tui.startCount())

	err = router.Start(context.Background(), newTaskID(t), "/wt", false, models.LaunchOptions{Runtime: &codexID, Interactive: true}, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, tui.startCount(), "the terminal adapter starts a terminal task")
}

// The codex chat has no btw: a side question about a codex task is refused as unsupported, as for any runtime without one.
func TestCodexChatHasNoBtw(t *testing.T) {
	codexID := mustRuntimeID(t, "codex")
	router, err := NewAgentRuntimeRouter(map[models.RuntimeID]outbound.AgentRuntime{codexID: &fakeAgentRuntime{}})
	require.NoError(t, err)
	taskID := newTaskID(t)
	require.NoError(t, router.Start(context.Background(), taskID, "/wt", false, models.LaunchOptions{Runtime: &codexID}, nil))

	called := false
	err = router.Ask(context.Background(), taskID, "/wt", "", mustQuestion(t, "hola"), func(models.BtwEvent) {
		called = true
	})

	assert.ErrorIs(t, err, werrors.ErrBtwUnsupported)
	assert.False(t, called, "an unsupported runtime must not emit events")
}
