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

// The session of the old agent is forgotten once it stopped and before the new one starts, so a btw question never
// forks the session the user restarted from.
func TestNewSessionForgetsTheStoredSessionBeforeTheNewAgentStarts(t *testing.T) {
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

	assert.Equal(t, []string{"stop", "flush"}, sessions.clearedAfter, "cleared after the old agent stopped, before the new one starts")
	_, ok := sessions.session(task.ID)
	assert.False(t, ok, "the new agent has not reported its session yet")
	assert.Equal(t, []string{"stop", "flush", "start"}, fx.runtime.calls)
}

// A session that cannot be forgotten is logged, not fatal: the new agent reports its own session when it starts.
func TestNewSessionStillStartsWhenTheStoredSessionCannotBeCleared(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	sessions := newAgentSessionsFake()
	sessions.clearErr = errors.New("database is locked")
	newSession := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.NoError(t, newSession.Execute(context.Background(), task.ID))

	assert.Equal(t, []string{"start"}, fx.runtime.calls)
}
