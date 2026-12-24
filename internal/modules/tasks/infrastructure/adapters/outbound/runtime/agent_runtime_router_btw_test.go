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

func mustQuestion(t *testing.T, raw string) models.BtwQuestion {
	t.Helper()
	question, err := models.NewBtwQuestion(raw)
	require.NoError(t, err)
	return question
}

// withBtw registers one btw adapter per runtime on the router, as the composition root does.
func withBtw(t *testing.T, router *AgentRuntimeRouter, adapters map[string]outbound.BtwRuntime) *AgentRuntimeRouter {
	t.Helper()
	byID := make(map[models.RuntimeID]outbound.BtwRuntime, len(adapters))
	for name, adapter := range adapters {
		byID[mustRuntimeID(t, name)] = adapter
	}
	router, err := router.WithBtw(byID)
	require.NoError(t, err)
	return router
}

// Each runtime answers btw with its own adapter: the one of the runtime the task was started with.
func TestRouterAskDelegatesToTheBtwAdapterOfTheTaskRuntime(t *testing.T) {
	cases := []struct {
		name    string
		runtime string
	}{
		{name: "gentle-shell", runtime: gentleShellID},
		{name: "pi", runtime: "pi"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gentleShellBtw := &fakeBtwAgentRuntime{}
			piBtw := &fakeBtwAgentRuntime{}
			router := withBtw(t, newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{}), map[string]outbound.BtwRuntime{
				gentleShellID: gentleShellBtw,
				"pi":          piBtw,
			})
			taskID := newTaskID(t)
			require.NoError(t, startWith(t, router, taskID, tc.runtime))

			var got []models.BtwEvent
			err := router.Ask(context.Background(), taskID, "/work", "3f2c9d1e-aa", mustQuestion(t, "¿qué cambió?"), func(event models.BtwEvent) {
				got = append(got, event)
			})

			require.NoError(t, err)
			assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("respuesta"), models.NewBtwDone(7)}, got)
			forked, other := piBtw, gentleShellBtw
			if tc.runtime == gentleShellID {
				forked, other = gentleShellBtw, piBtw
			}
			assert.Equal(t, taskID, forked.askTask)
			assert.Equal(t, "/work", forked.askCwd)
			assert.Equal(t, "3f2c9d1e-aa", forked.askSession, "the session of the task reaches the runtime that forks it")
			assert.Equal(t, "¿qué cambió?", forked.askQuestion)
			assert.Empty(t, other.askQuestion, "the other runtime's adapter must not fork the task")
		})
	}
}

// A launch that names no runtime gets the btw adapter of the one the resolver picks.
func TestRouterAskUsesTheBtwAdapterOfTheResolvedDefaultRuntime(t *testing.T) {
	btw := &fakeBtwAgentRuntime{}
	router := withBtw(t, newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{}), map[string]outbound.BtwRuntime{"pi": btw})
	piID := mustRuntimeID(t, "pi")
	router.WithResolver(func(context.Context, models.RuntimeID) (models.RuntimeID, error) { return piID, nil })
	taskID := newTaskID(t)
	require.NoError(t, router.Start(context.Background(), taskID, "/tmp", false, models.LaunchOptions{}, &fakeEventSink{}))

	err := router.Ask(context.Background(), taskID, "/work", "", mustQuestion(t, "hola"), func(models.BtwEvent) {})

	require.NoError(t, err)
	assert.Equal(t, "hola", btw.askQuestion)
}

func TestRouterAskIsUnsupportedForARuntimeWithoutBtw(t *testing.T) {
	gentleShellBtw := &fakeBtwAgentRuntime{}
	router := withBtw(t, newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{}), map[string]outbound.BtwRuntime{
		gentleShellID: gentleShellBtw,
	})
	taskID := newTaskID(t)
	require.NoError(t, startWith(t, router, taskID, "pi"))

	called := false
	err := router.Ask(context.Background(), taskID, "/work", "", mustQuestion(t, "hola"), func(models.BtwEvent) {
		called = true
	})

	assert.ErrorIs(t, err, werrors.ErrBtwUnsupported)
	assert.False(t, called, "an unsupported runtime must not emit events")
	assert.Empty(t, gentleShellBtw.askQuestion)
}

// A task run in a terminal has no chat session to fork here: btw is refused for it, as it is for claude today.
func TestRouterAskIsUnsupportedForATaskRunInATerminal(t *testing.T) {
	btw := &fakeBtwAgentRuntime{}
	router := withBtw(t, newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{}), map[string]outbound.BtwRuntime{"pi": btw})
	router, err := router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{
		mustRuntimeID(t, "pi"): &fakeAgentRuntime{},
	})
	require.NoError(t, err)
	taskID := newTaskID(t)
	piID := mustRuntimeID(t, "pi")
	require.NoError(t, router.Start(context.Background(), taskID, "/tmp", false,
		models.LaunchOptions{Runtime: &piID, Interactive: true}, &fakeEventSink{}))

	err = router.Ask(context.Background(), taskID, "/work", "", mustQuestion(t, "hola"), func(models.BtwEvent) {
		t.Fatal("a terminal task must not emit btw events")
	})

	assert.ErrorIs(t, err, werrors.ErrBtwUnsupported)
	assert.Empty(t, btw.askQuestion)
}

func TestRouterAskNeedsATaskThatWasStarted(t *testing.T) {
	btw := &fakeBtwAgentRuntime{}
	router := withBtw(t, newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{}), map[string]outbound.BtwRuntime{gentleShellID: btw})

	err := router.Ask(context.Background(), newTaskID(t), "/work", "", mustQuestion(t, "hola"), func(models.BtwEvent) {
		t.Fatal("a task that never started must not emit events")
	})

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Empty(t, btw.askQuestion)
}

func TestRouterWithBtwRejectsAnUnregisteredRuntimeAndANilAdapter(t *testing.T) {
	router := newRouter(t, &fakeAgentRuntime{}, &fakeAgentRuntime{})

	_, err := router.WithBtw(map[models.RuntimeID]outbound.BtwRuntime{mustRuntimeID(t, "cursor"): &fakeBtwAgentRuntime{}})
	assert.Error(t, err, "a btw adapter must belong to a registered runtime")

	_, err = router.WithBtw(map[models.RuntimeID]outbound.BtwRuntime{mustRuntimeID(t, "pi"): nil})
	assert.Error(t, err, "a nil btw adapter would fail on its first call")
}
