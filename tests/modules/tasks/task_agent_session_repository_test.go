package tasks_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task keeps one claude session: storing a session replaces the one it had, and clearing it forgets it. Clearing a
// task without one does nothing.
func TestTaskAgentSessionIsStoredReplacedAndCleared(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := newTask(t, insertWorkspace(t, repo.DB, "/repos/sessions"), "uno", models.StatusIdle)
	insertTask(t, repo, task)

	_, ok, err := repo.AgentSessions.Find(bg(), task.ID)
	require.NoError(t, err)
	assert.False(t, ok, "a task starts without a session")

	require.NoError(t, repo.AgentSessions.Set(bg(), task.ID, "s-1", fixedClock))
	sessionID, ok, err := repo.AgentSessions.Find(bg(), task.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "s-1", sessionID)

	require.NoError(t, repo.AgentSessions.Set(bg(), task.ID, "s-2", fixedClock.Add(time.Minute)))
	sessionID, _, err = repo.AgentSessions.Find(bg(), task.ID)
	require.NoError(t, err)
	assert.Equal(t, "s-2", sessionID, "the newer session replaces the stored one")

	require.NoError(t, repo.AgentSessions.Clear(bg(), task.ID))
	_, ok, err = repo.AgentSessions.Find(bg(), task.ID)
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, repo.AgentSessions.Clear(bg(), task.ID), "clearing twice is not an error")
}

// The session leaves with its task, as the questions do.
func TestDeletingATaskRemovesItsAgentSession(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := newTask(t, insertWorkspace(t, repo.DB, "/repos/sessions"), "uno", models.StatusBacklog)
	insertTask(t, repo, task)
	require.NoError(t, repo.AgentSessions.Set(bg(), task.ID, "s-1", fixedClock))

	deleted, err := repo.Tasks.DeleteIfBacklog(bg(), task.ID)
	require.NoError(t, err)
	require.True(t, deleted)

	var rows int
	require.NoError(t, repo.DB.QueryRow(`SELECT COUNT(*) FROM task_agent_sessions WHERE task_id = ?`, task.ID.String()).Scan(&rows))
	assert.Zero(t, rows, "the session row is removed with its task")
}
