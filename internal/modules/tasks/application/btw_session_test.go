package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// newBtwWithSessions wires the use case over a task whose runtime is capable, with the session store given.
func newBtwWithSessions(t *testing.T, task models.Task, port *btwRuntimeFake, sessions *agentSessionsFake) *application.Btw {
	t.Helper()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, newBtwStoreFake(), clock, btwUUIDs)
	btw.SetAgentSessions(sessions)
	t.Cleanup(btw.Close)
	return btw
}

// The fork resumes the session the task's main agent reported.
func TestBtwAskForksTheSessionTheTaskReported(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-1"
	btw := newBtwWithSessions(t, task, port, sessions)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	awaitAsks(t, port, 1)
	assert.Equal(t, "s-1", port.asked()[0].sessionID)
}

// Without a stored session the fork gets none, and the runtime continues the latest session of the folder.
func TestBtwAskForksWithoutASessionWhenNoneIsStored(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	btw := newBtwWithSessions(t, task, port, newAgentSessionsFake())

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	awaitAsks(t, port, 1)
	assert.Empty(t, port.asked()[0].sessionID)
}

// A session that cannot be read refuses the question: nothing is stored and no fork starts, so the answer never comes
// from the wrong session.
func TestBtwAskIsRefusedWhenTheSessionCannotBeRead(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	sessions := newAgentSessionsFake()
	sessions.findErr = errors.New("database is locked")
	btw := newBtwWithSessions(t, task, port, sessions)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.Error(t, err)
	assert.Empty(t, port.asked())
	stored, err := btw.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)
}
