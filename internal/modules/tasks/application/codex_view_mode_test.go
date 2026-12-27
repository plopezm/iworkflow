package application_test

import (
	"context"
	"errors"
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

// fakeDefaultRuntime is the default agent of the user, as the port reports it.
type fakeDefaultRuntime struct {
	runtime string
	err     error
}

func (f fakeDefaultRuntime) DefaultRuntime(context.Context) (string, error) { return f.runtime, f.err }

// A task with no agent of its own runs the default agent: when that is codex, the task is shown in its terminal even though
// the user's default mode is chat, so the page and the launch agree.
func TestTasksOfTheDefaultCodexAgentAreShownInTheirTerminal(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeChat}).WithDefaultRuntime(fakeDefaultRuntime{runtime: "codex"})

	assert.Equal(t, models.AgentViewModeTerminal, lifecycle.EffectiveViewMode(context.Background(), models.Task{}))
	assert.Equal(t, models.AgentViewModeTerminal, lifecycle.EffectiveViewMode(context.Background(), models.Task{ViewMode: models.AgentViewModeChat}))
}

// A default agent that is not codex keeps the user's mode, and an unreadable default keeps chat.
func TestDefaultRuntimeOtherThanCodexOrUnreadableKeepsChat(t *testing.T) {
	t.Parallel()
	for _, source := range []fakeDefaultRuntime{{runtime: "pi"}, {err: errors.New("db down")}} {
		lifecycle, _ := newLifecycle(newFakeRepository())
		lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeChat}).WithDefaultRuntime(source)

		assert.Equal(t, models.AgentViewModeChat, lifecycle.EffectiveViewMode(context.Background(), models.Task{}), source.runtime)
	}
}
