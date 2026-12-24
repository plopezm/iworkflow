package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// failedSessionWrite makes the write of the session reported for the task fail for good, so it is held, then recovers the store.
func failedSessionWrite(t *testing.T, lifecycle *application.TaskLifecycle, id models.TaskID) (*agentSessionsFake, *application.HandleAgentEvent) {
	t.Helper()
	sessions := newAgentSessionsFake()
	sessions.setFailures = 3
	handle := application.NewHandleAgentEvent(lifecycle, clock)
	handle.SetAgentSessions(sessions)
	require.Error(t, handle.Execute(context.Background(), id, models.AgentSessionChanged{SessionRef: "s-old"}))
	sessions.setFailures = 0
	return sessions, handle
}

// A held session belongs to the run that reported it: «Sesión nueva» replaces that run, so the next event must not write it back over the pending mark.
func TestNewSessionDropsTheHeldSessionSoTheNextEventDoesNotRestoreIt(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.runtime.running[task.ID] = true
	sessions, handle := failedSessionWrite(t, fx.lifecycle, task.ID)
	newSession := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.NoError(t, newSession.Execute(context.Background(), task.ID))
	require.NoError(t, handle.Execute(context.Background(), task.ID, models.TextDelta{Delta: "hola"}))

	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Empty(t, sessionID, "the pending mark of the new session survives the next event")
}

// A reset forgets the held session too: the next event must not store the session of the replaced run.
func TestResetDropsTheHeldSessionSoTheNextEventDoesNotRestoreIt(t *testing.T) {
	t.Parallel()
	task, fixture := newResetFixture(models.StatusIdle)
	sessions, handle := failedSessionWrite(t, fixture.lifecycle, task.ID)
	reset := fixture.useCase()
	reset.SetAgentSessions(sessions)

	require.NoError(t, reset.Execute(context.Background(), task.ID))
	require.NoError(t, handle.Execute(context.Background(), task.ID, models.TextDelta{Delta: "hola"}))

	_, stored := sessions.session(task.ID)
	assert.False(t, stored, "the session of the replaced run is not written back")
}
