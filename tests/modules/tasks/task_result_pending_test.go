package tasks_test

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
)

// The SQLite repository is the durable ResultSyncState of the node results (S10).
var _ outbound.ResultSyncState = (*persistence.TaskRepository)(nil)

// openMigratedFile opens (or reopens) the database file at path with the migrations applied, closed when the test ends.
func openMigratedFile(t *testing.T, path string) *sql.DB {
	t.Helper()
	handle, err := db.Open(bg(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	require.NoError(t, db.Migrate(bg(), handle))
	return handle
}

// insertRemoteAwaitingReview stores a task on a node that awaits review, the state a finished remote task is in.
func insertRemoteAwaitingReview(t *testing.T, handle *sql.DB, repo *persistence.TaskRepository) models.Task {
	t.Helper()
	workspaceID := insertWorkspace(t, handle, "/repos/remote")
	task := newTask(t, workspaceID, "remoto", models.StatusAwaitingReview)
	task.NodeID = "node-1"
	require.NoError(t, repo.Insert(bg(), task))
	return task
}

// A pending mark survives a restart of the master: after the database is reopened the list still returns the task,
// so the retry can complete the sync (S10).
func TestMarkedResultIsListedAndSurvivesARestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "restart.db")
	handle := openMigratedFile(t, path)
	clock := newTestClock()
	repo := persistence.NewTaskRepository(handle, clock.Now)
	task := insertRemoteAwaitingReview(t, handle, repo)
	since := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	require.NoError(t, repo.MarkResultPending(bg(), task.ID, since))
	pending, err := repo.ListResultPending(bg())
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, task.ID, pending[0].ID)
	assert.Equal(t, "node-1", pending[0].NodeID)
	require.NotNil(t, pending[0].ResultPendingSince)
	assert.True(t, pending[0].ResultPendingSince.Equal(since))

	require.NoError(t, handle.Close())
	reopened := openMigratedFile(t, path)
	restarted := persistence.NewTaskRepository(reopened, clock.Now)
	afterRestart, err := restarted.ListResultPending(bg())
	require.NoError(t, err)
	require.Len(t, afterRestart, 1, "the pending result must survive the restart")
	assert.Equal(t, task.ID, afterRestart[0].ID)
}

// Marking a task that is already pending keeps the instant the pending state began.
func TestMarkingAPendingResultKeepsItsFirstInstant(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := insertRemoteAwaitingReview(t, repo.DB, repo.Tasks)
	first := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, first))
	require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, first.Add(time.Hour)))

	got, err := repo.Tasks.Find(bg(), task.ID)
	require.NoError(t, err)
	require.NotNil(t, got.ResultPendingSince)
	assert.True(t, got.ResultPendingSince.Equal(first), "the first instant is kept, got %s", got.ResultPendingSince)
}

// Clearing removes the mark; clearing a task that is not pending is not an error.
func TestClearingRemovesThePendingMark(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := insertRemoteAwaitingReview(t, repo.DB, repo.Tasks)
	require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)))

	require.NoError(t, repo.Tasks.ClearResultPending(bg(), task.ID))
	require.NoError(t, repo.Tasks.ClearResultPending(bg(), task.ID), "clearing twice is not an error")

	pending, err := repo.Tasks.ListResultPending(bg())
	require.NoError(t, err)
	assert.Empty(t, pending)
	got, err := repo.Tasks.Find(bg(), task.ID)
	require.NoError(t, err)
	assert.Nil(t, got.ResultPendingSince)
}

func TestMarkingAMissingTaskIsNotFound(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	err := repo.Tasks.MarkResultPending(bg(), newTaskID(t), time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC))
	assert.ErrorContains(t, err, "tarea no encontrada")
}

// A task that leaves review (merged, discarded, reset) must not keep a pending mark: a stale mark would show the badge
// and let the retry touch a worktree the user already moved on from.
func TestLeavingAwaitingReviewClearsThePendingMark(t *testing.T) {
	t.Parallel()
	cases := map[string]func(repo *persistence.TaskRepository, id models.TaskID) error{
		"merged": func(repo *persistence.TaskRepository, id models.TaskID) error {
			return repo.UpdateStatus(bg(), id, models.StatusMerged, nil)
		},
		"discarded": func(repo *persistence.TaskRepository, id models.TaskID) error {
			return repo.UpdateStatus(bg(), id, models.StatusDiscarded, nil)
		},
		"reset to backlog": func(repo *persistence.TaskRepository, id models.TaskID) error {
			_, err := repo.ResetToBacklog(bg(), id)
			return err
		},
	}
	for name, leave := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			task := insertRemoteAwaitingReview(t, repo.DB, repo.Tasks)
			require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)))

			require.NoError(t, leave(repo.Tasks, task.ID))

			pending, err := repo.Tasks.ListResultPending(bg())
			require.NoError(t, err)
			assert.Empty(t, pending, "a task that left review keeps no pending mark")
			got, err := repo.Tasks.Find(bg(), task.ID)
			require.NoError(t, err)
			assert.Nil(t, got.ResultPendingSince)
		})
	}
}

// Writing the review status again keeps the mark: the pending state belongs to the review.
func TestReviewStatusWriteKeepsThePendingMark(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/remote")
	task := newTask(t, workspaceID, "remoto", models.StatusFinishing)
	task.NodeID = "node-1"
	require.NoError(t, repo.Tasks.Insert(bg(), task))
	require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)))

	require.NoError(t, repo.Tasks.UpdateStatus(bg(), task.ID, models.StatusAwaitingReview, nil))

	pending, err := repo.Tasks.ListResultPending(bg())
	require.NoError(t, err)
	require.Len(t, pending, 1, "moving into review keeps the mark written before the transition")
}

// The pending list is the review's: a stale mark on a task in another status (a write that moved the task on without
// clearing the mark) is not listed, so the retry never touches a task that is not awaiting review.
func TestListingPendingResultsSkipsAStaleMarkOnATaskThatLeftReview(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := insertRemoteAwaitingReview(t, repo.DB, repo.Tasks)
	require.NoError(t, repo.Tasks.MarkResultPending(bg(), task.ID, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)))
	_, err := repo.DB.ExecContext(bg(), "UPDATE tasks SET status = 'running' WHERE id = ?", task.ID.String())
	require.NoError(t, err)

	pending, err := repo.Tasks.ListResultPending(bg())
	require.NoError(t, err)
	assert.Empty(t, pending, "a stale mark on a task that is not awaiting review is not a pending result")
}
