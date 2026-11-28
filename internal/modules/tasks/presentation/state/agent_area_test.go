package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestAgentAreaOfChoosesTheBodyOfTheTask(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		view state.TaskDetailView
		want state.AgentArea
	}{
		{"a chat task shows the chat", state.TaskDetailView{ViewMode: "chat", TerminalSessionID: "s"}, state.AgentAreaChat},
		{"a terminal task with its session shows the terminal", state.TaskDetailView{ViewMode: state.ViewModeTerminal, TerminalSessionID: "s"}, state.AgentAreaTerminal},
		{"a starting terminal task without its session shows the placeholder", state.TaskDetailView{ViewMode: state.ViewModeTerminal, TerminalStarting: true}, state.AgentAreaStarting},
		{"a terminal task that fell back to chat shows the chat", state.TaskDetailView{ViewMode: state.ViewModeTerminal}, state.AgentAreaChat},
		{"an empty view mode is chat", state.TaskDetailView{}, state.AgentAreaChat},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, state.AgentAreaOf(tt.view))
		})
	}
}

func TestAgentAreaRefreshOnlyForThePlaceholder(t *testing.T) {
	t.Parallel()
	starting := state.TaskDetailView{ViewMode: state.ViewModeTerminal, TerminalStarting: true, Scope: "sc1"}
	starting.Task.ID = "t-1"
	attrs := state.AgentAreaRefresh(starting)
	assert.Equal(t, "/tasks/t-1/agent-area?scope=sc1", attrs["hx-get"])
	assert.Equal(t, "every 1s", attrs["hx-trigger"])
	assert.Equal(t, "morph:outerHTML", attrs["hx-swap"])
	assert.Equal(t, "this:replace", attrs["hx-sync"])

	assert.Nil(t, state.AgentAreaRefresh(state.TaskDetailView{ViewMode: state.ViewModeTerminal, TerminalSessionID: "s"}))
	assert.Nil(t, state.AgentAreaRefresh(state.TaskDetailView{}))
}

func TestValidAgentAreaScopeAcceptsOnlyGeneratedScopes(t *testing.T) {
	t.Parallel()
	assert.True(t, state.ValidAgentAreaScope("abc123"))
	assert.False(t, state.ValidAgentAreaScope(""))
	assert.False(t, state.ValidAgentAreaScope("ABC"))
	assert.False(t, state.ValidAgentAreaScope("a&b"))
	assert.False(t, state.ValidAgentAreaScope("abcdefghijklmnopq"), "longer than 16")
}
