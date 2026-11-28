package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// newInteractiveRouter registers gentle-shell (default), pi and claude in chat, and pi and gentle-shell as terminal
// adapters, the way the composition root does.
func newInteractiveRouter(t *testing.T, chat map[string]outbound.AgentRuntime, terminal map[string]outbound.AgentRuntime) *AgentRuntimeRouter {
	t.Helper()
	runtimes := make(map[models.RuntimeID]outbound.AgentRuntime, len(chat))
	for name, adapter := range chat {
		runtimes[mustRuntimeID(t, name)] = adapter
	}
	router, err := NewAgentRuntimeRouter(mustRuntimeID(t, gentleShellID), runtimes)
	require.NoError(t, err)
	interactive := make(map[models.RuntimeID]outbound.AgentRuntime, len(terminal))
	for name, adapter := range terminal {
		interactive[mustRuntimeID(t, name)] = adapter
	}
	router, err = router.WithInteractive(interactive)
	require.NoError(t, err)
	return router
}

func startInteractive(t *testing.T, router *AgentRuntimeRouter, taskID models.TaskID, runtime string, interactive bool) error {
	t.Helper()
	options := models.LaunchOptions{Interactive: interactive}
	if runtime != "" {
		id := mustRuntimeID(t, runtime)
		options.Runtime = &id
	}
	return router.Start(context.Background(), taskID, "/tmp", false, options, &fakeEventSink{})
}

func TestInteractivePiAndGentleShellLaunchTheTerminalRuntime(t *testing.T) {
	for _, runtime := range []string{"", "pi", gentleShellID} {
		t.Run("runtime="+runtime, func(t *testing.T) {
			chat := &fakeAgentRuntime{}
			terminal := &fakeAgentRuntime{}
			router := newInteractiveRouter(t,
				map[string]outbound.AgentRuntime{gentleShellID: chat, "pi": chat},
				map[string]outbound.AgentRuntime{gentleShellID: terminal, "pi": terminal},
			)

			require.NoError(t, startInteractive(t, router, newTaskID(t), runtime, true))
			assert.Equal(t, 1, terminal.startCount())
			assert.Equal(t, 0, chat.startCount())
		})
	}
}

func TestInteractiveClaudeLaunchesTheTerminalRuntime(t *testing.T) {
	chat := &fakeAgentRuntime{}
	terminal := &fakeAgentRuntime{}
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{gentleShellID: &fakeAgentRuntime{}, "claude": chat},
		map[string]outbound.AgentRuntime{gentleShellID: &fakeAgentRuntime{}, "claude": terminal},
	)

	require.NoError(t, startInteractive(t, router, newTaskID(t), "claude", true))
	assert.Equal(t, 1, terminal.startCount(), "claude runs its own TUI in the terminal session")
	assert.Equal(t, 0, chat.startCount())
}

func TestInteractiveRuntimeWithoutATerminalUIStillFallsBackToChat(t *testing.T) {
	chat := &fakeAgentRuntime{}
	terminal := &fakeAgentRuntime{}
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{gentleShellID: &fakeAgentRuntime{}, "cursor": chat},
		map[string]outbound.AgentRuntime{gentleShellID: terminal},
	)

	require.NoError(t, startInteractive(t, router, newTaskID(t), "cursor", true))
	assert.Equal(t, 1, chat.startCount(), "cursor has no terminal UI, so it runs in chat")
	assert.Equal(t, 0, terminal.startCount())
}

func TestANonInteractiveLaunchKeepsTheChatRuntime(t *testing.T) {
	chat := &fakeAgentRuntime{}
	terminal := &fakeAgentRuntime{}
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{gentleShellID: chat, "pi": &fakeAgentRuntime{}},
		map[string]outbound.AgentRuntime{gentleShellID: terminal},
	)

	require.NoError(t, startInteractive(t, router, newTaskID(t), "", false))
	assert.Equal(t, 1, chat.startCount())
	assert.Equal(t, 0, terminal.startCount())
}

func TestTheTerminalRuntimeServesTheLaterCommandsOfItsTask(t *testing.T) {
	chat := &fakeAgentRuntime{}
	terminal := &fakeAgentRuntime{}
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{gentleShellID: chat},
		map[string]outbound.AgentRuntime{gentleShellID: terminal},
	)
	id := newTaskID(t)

	require.NoError(t, startInteractive(t, router, id, "", true))
	require.NoError(t, router.Send(context.Background(), id, models.PromptCommand{Message: "x"}))
	assert.Equal(t, 1, terminal.sendCount())
	assert.Equal(t, 0, chat.sendCount())
}

func TestWithInteractiveRejectsAnUnregisteredRuntime(t *testing.T) {
	router, err := NewAgentRuntimeRouter(mustRuntimeID(t, gentleShellID), map[models.RuntimeID]outbound.AgentRuntime{
		mustRuntimeID(t, gentleShellID): &fakeAgentRuntime{},
	})
	require.NoError(t, err)
	_, err = router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{mustRuntimeID(t, "pi"): &fakeAgentRuntime{}})
	require.Error(t, err)
}
