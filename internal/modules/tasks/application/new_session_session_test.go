package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// «Sesión nueva» marks the session of the task pending before the old agent stops, and the new agent starts with that
// mark: the old session is no longer stored, so a btw question never forks the session the user restarted from, not
// even through --continue, until the new agent reports its own session.
func TestNewSessionMarksTheSessionPendingBeforeTheOldAgentStops(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.runtime.running[task.ID] = true
	sessions := newAgentSessionsFake()
	sessions.snapshot = func() []string { return append([]string(nil), fx.runtime.calls...) }
	sessions.ids[task.ID] = "s-old"
	newSession := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.NoError(t, newSession.Execute(context.Background(), task.ID))

	assert.Empty(t, sessions.recordedAfter, "marked before the old agent stops")
	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok, "the task keeps a pending mark until the new agent reports")
	assert.Empty(t, sessionID, "the old session is no longer stored")
	assert.Equal(t, []string{"stop", "flush", "start"}, fx.runtime.calls)
}

// A mark that cannot be stored changes nothing: the old agent keeps running and the old session stays the task's.
func TestNewSessionChangesNothingWhenThePendingMarkCannotBeStored(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.runtime.running[task.ID] = true
	sessions := newAgentSessionsFake()
	sessions.setErr = errors.New("database is locked")
	sessions.ids[task.ID] = "s-old"
	newSession := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.Error(t, newSession.Execute(context.Background(), task.ID))

	assert.Empty(t, fx.runtime.calls, "neither the old agent stops nor the new one starts")
	assert.True(t, fx.runtime.running[task.ID])
	sessionID, _ := sessions.session(task.ID)
	assert.Equal(t, "s-old", sessionID)
}

// When the old agent cannot stop, the restart fails and the old session is stored again: the old agent still runs it.
func TestNewSessionRestoresTheOldSessionWhenTheOldAgentCannotStop(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.runtime.running[task.ID] = true
	fx.runtime.stopErr = errors.New("stop refused")
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-old"
	newSession := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.Error(t, newSession.Execute(context.Background(), task.ID))

	assert.NotContains(t, fx.runtime.calls, "start")
	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Equal(t, "s-old", sessionID, "the session of the agent that still runs is restored")
}

// lateSessionFlusher handles, while the stop is flushed, a session report the old agent sent before it stopped.
type lateSessionFlusher struct{ report func() }

func (f lateSessionFlusher) Flush() { f.report() }

// A report of the old agent handled during the stop never outlives «Sesión nueva»: the mark is stored again after it.
func TestNewSessionKeepsThePendingMarkWhenTheOldAgentReportsWhileStopping(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.runtime.running[task.ID] = true
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-old"
	late := lateSessionFlusher{report: func() {
		require.NoError(t, sessions.Set(context.Background(), task.ID, "s-old", time.Time{}))
	}}
	newSession := fx.newSession(late, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.NoError(t, newSession.Execute(context.Background(), task.ID))

	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Empty(t, sessionID, "the late report of the old agent is discarded")
}
