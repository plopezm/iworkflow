package codex

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
)

// noEvents is a sink that must never be called: a refused chat launch delivers nothing.
type noEvents struct{ t *testing.T }

func (s noEvents) Handle(_ context.Context, _ models.TaskID, event models.AgentEvent) {
	s.t.Fatalf("a refused codex chat delivered an event: %T", event)
}

var _ inbound.AgentEventSink = noEvents{}

func newTaskID(t *testing.T) models.TaskID {
	t.Helper()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	return id
}

// Codex has no chat yet (its app-server is a later phase): a chat launch is refused with its message, and nothing starts.
func TestCodexChatLaunchIsRefusedWithItsMessage(t *testing.T) {
	adapter := NewChatUnavailable()
	id := newTaskID(t)

	err := adapter.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, noEvents{t: t})

	require.ErrorIs(t, err, werrors.Unsupported(chatUnavailableMessage))
	assert.False(t, adapter.IsRunning(context.Background(), id))
}

// A command to a codex task in chat is refused too, and it is not kept for a later launch.
func TestCodexChatCommandsAreRefused(t *testing.T) {
	adapter := NewChatUnavailable()
	id := newTaskID(t)

	err := adapter.Send(context.Background(), id, models.PromptCommand{Message: "hola"})

	require.ErrorIs(t, err, werrors.Unsupported(chatUnavailableMessage))
}

// The adapter declares no capability: the UI offers no chat action for codex.
func TestCodexChatDeclaresNoCapability(t *testing.T) {
	adapter := NewChatUnavailable()

	assert.Equal(t, models.MinimalAgentCapabilities(), adapter.RuntimeCapabilities(nil))
	assert.Equal(t, models.MinimalAgentCapabilities(), adapter.Capabilities(newTaskID(t)))
	assert.Empty(t, adapter.Subagents(context.Background(), newTaskID(t)))
	adapter.StopAll(context.Background())
	require.NoError(t, adapter.Stop(context.Background(), newTaskID(t)))
}
