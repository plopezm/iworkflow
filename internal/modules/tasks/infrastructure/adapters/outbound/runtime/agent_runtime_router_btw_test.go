package runtime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

func mustQuestion(t *testing.T, raw string) models.BtwQuestion {
	t.Helper()
	question, err := models.NewBtwQuestion(raw)
	require.NoError(t, err)
	return question
}

func TestRouterAskDelegatesToTheRuntimeOfTheTask(t *testing.T) {
	btw := &fakeBtwAgentRuntime{}
	router := newRouter(t, btw, &fakeAgentRuntime{})
	taskID := newTaskID(t)
	require.NoError(t, startWith(t, router, taskID, ""))

	var got []models.BtwEvent
	err := router.Ask(context.Background(), taskID, "/work", "3f2c9d1e-aa", mustQuestion(t, "¿qué cambió?"), func(event models.BtwEvent) {
		got = append(got, event)
	})

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("respuesta"), models.NewBtwDone(7)}, got)
	assert.Equal(t, taskID, btw.askTask)
	assert.Equal(t, "/work", btw.askCwd)
	assert.Equal(t, "3f2c9d1e-aa", btw.askSession, "the session of the task reaches the runtime that forks it")
	assert.Equal(t, "¿qué cambió?", btw.askQuestion)
}

func TestRouterAskIsUnsupportedForARuntimeWithoutBtw(t *testing.T) {
	pi := &fakeAgentRuntime{}
	router := newRouter(t, &fakeAgentRuntime{}, pi)
	taskID := newTaskID(t)
	require.NoError(t, startWith(t, router, taskID, "pi"))

	called := false
	err := router.Ask(context.Background(), taskID, "/work", "", mustQuestion(t, "hola"), func(models.BtwEvent) {
		called = true
	})

	assert.ErrorIs(t, err, werrors.ErrBtwUnsupported)
	assert.False(t, called, "an unsupported runtime must not emit events")
}

func TestRouterAskNeedsATaskThatWasStarted(t *testing.T) {
	btw := &fakeBtwAgentRuntime{}
	router := newRouter(t, btw, &fakeAgentRuntime{})

	err := router.Ask(context.Background(), newTaskID(t), "/work", "", mustQuestion(t, "hola"), func(models.BtwEvent) {
		t.Fatal("a task that never started must not emit events")
	})

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Empty(t, btw.askQuestion)
}
