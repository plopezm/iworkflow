package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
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
	conversations, err := btw.Conversations(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Empty(t, conversations)
}

// While «Sesión nueva» or a start waits for the new agent to report its session, the stored session is the pending mark:
// the question is refused, so no fork resumes the old session, and none continues the folder's latest one.
func TestBtwAskIsRefusedWhileTheNewSessionIsPending(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = ""
	btw := newBtwWithSessions(t, task, port, sessions)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Empty(t, port.asked(), "no fork starts while the session is pending")
	conversations, err := btw.Conversations(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Empty(t, conversations)
}

// A stored session that claude no longer has is forgotten, and the question is answered by the latest session of the
// folder: the fork is asked again without a session.
func TestBtwAskFallsBackToContinueWhenTheStoredSessionIsGone(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	port.ask = func(_ context.Context, sink func(models.BtwEvent)) error {
		if len(port.asked()) == 1 {
			return werrors.ErrBtwSessionGone
		}
		sink(models.NewBtwDelta("ok"))
		sink(models.NewBtwDone(1))
		return nil
	}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-gone"
	btw := newBtwWithSessions(t, task, port, sessions)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	awaitIdle(t, btw, task.ID)
	calls := port.asked()
	require.Len(t, calls, 2)
	assert.Equal(t, "s-gone", calls[0].sessionID)
	assert.Empty(t, calls[1].sessionID, "the second fork continues the folder")
	assert.Equal(t, models.BtwTurnDone, lastTurnStatus(t, btw, task.ID))
	_, stillStored := sessions.session(task.ID)
	assert.False(t, stillStored, "the gone session is forgotten")
}

// A fork that fails for another reason keeps the stored session: only a session claude no longer has is forgotten.
func TestBtwAskKeepsTheStoredSessionWhenTheForkFailsForAnotherReason(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{ask: func(context.Context, func(models.BtwEvent)) error { return errors.New("fork crashed") }}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-1"
	btw := newBtwWithSessions(t, task, port, sessions)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	awaitIdle(t, btw, task.ID)
	calls := port.asked()
	require.Len(t, calls, 1)
	sessionID, stillStored := sessions.session(task.ID)
	assert.True(t, stillStored)
	assert.Equal(t, "s-1", sessionID)
}
