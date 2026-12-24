package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// A task that names no runtime has its btw from the launch it recorded: only a chat launch on a runtime with a btw
// adapter has one. The router answers it for the task, before the use case forks anything.
func TestRouterBtwAvailableFollowsTheRecordedLaunch(t *testing.T) {
	ctx := context.Background()
	btw := &fakeBtwAgentRuntime{}
	router := withBtw(t, newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{}), map[string]outbound.BtwRuntime{"pi": btw})
	router, err := router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{
		mustRuntimeID(t, "pi"): &fakeAgentRuntime{},
	})
	require.NoError(t, err)

	chat := newTaskID(t)
	require.NoError(t, startWith(t, router, chat, "pi"))
	terminal := newTaskID(t)
	piID := mustRuntimeID(t, "pi")
	require.NoError(t, router.Start(ctx, terminal, "/tmp", false,
		models.LaunchOptions{Runtime: &piID, Interactive: true}, &fakeEventSink{}))
	noBtw := newTaskID(t)
	require.NoError(t, startWith(t, router, noBtw, gentleShellID))
	never := newTaskID(t)

	assert.True(t, router.BtwAvailable(chat), "a chat launch on a runtime with a btw adapter offers btw")
	assert.False(t, router.BtwAvailable(terminal), "a terminal launch offers no btw")
	assert.False(t, router.BtwAvailable(noBtw), "a launch on a runtime without a btw adapter offers no btw")
	assert.False(t, router.BtwAvailable(never), "a task never launched offers no btw")

	require.NoError(t, router.Stop(ctx, chat))
	assert.False(t, router.BtwAvailable(chat), "a stopped task has no recorded launch")
}
