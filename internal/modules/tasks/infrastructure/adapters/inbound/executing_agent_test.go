package inbound

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

type runningRuntimes map[string]models.RuntimeID

func (r runningRuntimes) RunningRuntime(id models.TaskID) (models.RuntimeID, bool) {
	runtime, ok := r[id.String()]
	return runtime, ok
}

func TestExecutingAgentPrefersTheRunningRuntimeOverTheStoredOne(t *testing.T) {
	pi, err := models.ParseRuntimeID("pi")
	require.NoError(t, err)
	const running, idle = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	handlers := &BoardHandlers{uc: BoardUseCases{RunningRuntimes: runningRuntimes{running: pi}}}
	stored := "claude"

	assert.Equal(t, "pi", handlers.executingAgent(dto.TaskDTO{ID: running, AgentRuntime: &stored}))
	assert.Equal(t, "claude", handlers.executingAgent(dto.TaskDTO{ID: idle, AgentRuntime: &stored}))
	assert.Empty(t, handlers.executingAgent(dto.TaskDTO{ID: idle}))
}
