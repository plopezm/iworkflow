//go:build unix

package codex

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A turn the app-server refuses to start ends the agent: its process ends, the user sees why, and the task can be launched
// again (resumed) instead of refusing prompts while it stays alive.
func TestRefusedTurnEndsTheAgentSoItCanBeRelaunched(t *testing.T) {
	threadsDir := t.TempDir()
	adapter := fakeAdapter(t, threadsDir, filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	sink.waitFor(t, isSessionChanged)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "TURNO_RECHAZADO"}))
	sink.waitFor(t, func(event models.AgentEvent) bool {
		notice, ok := event.(models.Notice)
		return ok && notice.Message == "codex no pudo empezar el turno: turno rechazado simulado"
	})
	sink.waitFor(t, func(event models.AgentEvent) bool {
		_, ok := event.(models.ProcessExited)
		return ok
	})
	assert.False(t, adapter.IsRunning(context.Background(), taskID), "the task is not alive after the refusal")
	assert.Error(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "eco ok"}))

	relaunch := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), true, models.LaunchOptions{}, relaunch))
	relaunch.waitFor(t, isSessionChanged)
	assert.True(t, adapter.IsRunning(context.Background(), taskID))
}
