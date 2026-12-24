package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A start that launches a new agent marks the session pending before the agent starts: the session of an earlier run
// is never forked for a task that starts again, and the new agent reports its own session.
func TestStartMarksTheSessionPendingBeforeTheAgentStarts(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	sessions := newAgentSessionsFake()
	sessions.snapshot = func() []string { return append([]string(nil), fx.runtime.calls...) }
	sessions.ids[task.ID] = "s-old"
	useCase := fx.start(fixedUUID(uuid.MustParse("0b9f3c2e-1d4a-4e5b-8c6d-7e8f9a0b1c2d")))
	useCase.SetAgentSessions(sessions)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Empty(t, sessions.recordedAfter, "marked before the agent starts")
	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Empty(t, sessionID, "the earlier session is no longer stored")
	assert.NotEmpty(t, fx.runtime.calls, "the agent did start")
}

// A pending mark that cannot be stored stops the start before the agent starts: the launch fails, and the task ends
// failed as any launch failure does.
func TestStartDoesNotStartTheAgentWhenThePendingMarkCannotBeStored(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	sessions := newAgentSessionsFake()
	sessions.setErr = errors.New("database is locked")
	useCase := fx.start(fixedUUID(uuid.MustParse("0b9f3c2e-1d4a-4e5b-8c6d-7e8f9a0b1c2d")))
	useCase.SetAgentSessions(sessions)

	started, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, models.StatusFailed, started.Status)
	assert.Empty(t, fx.runtime.calls, "no agent is started without its pending mark")
}

// Resetting a task to backlog forgets its session: the task starts over with a new one.
func TestResetForgetsTheStoredSession(t *testing.T) {
	t.Parallel()
	task, fixture := newResetFixture(models.StatusIdle)
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-1"
	useCase := fixture.useCase()
	useCase.SetAgentSessions(sessions)

	require.NoError(t, useCase.Execute(context.Background(), task.ID))

	_, stored := sessions.session(task.ID)
	assert.False(t, stored)
}

// Discarding a task forgets its session: the task ended, and nothing forks its old session.
func TestDiscardForgetsTheStoredSession(t *testing.T) {
	t.Parallel()
	fx := newEndFixture(t, newTask(models.StatusIdle))
	sessions := newAgentSessionsFake()
	sessions.ids[fx.task.ID] = "s-1"
	useCase := application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime)
	useCase.SetAgentSessions(sessions)

	require.NoError(t, useCase.Execute(context.Background(), fx.task.ID))

	_, stored := sessions.session(fx.task.ID)
	assert.False(t, stored)
}
