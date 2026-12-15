package summaries_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence"
)

// seedTask inserts a workspace and a finished task of it, as the tasks module would, and returns the task id.
func seedTask(t *testing.T, handle *sql.DB) string {
	t.Helper()
	ctx := context.Background()
	workspaceID := uuid.NewString()
	taskID := uuid.NewString()
	_, err := handle.ExecContext(ctx,
		`INSERT INTO workspaces (id, name, path, base_branch, created_at) VALUES (?, 'ws', ?, 'main', '2026-12-01 10:00:00')`,
		workspaceID, "/repos/"+workspaceID)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `INSERT INTO tasks (id, workspace_id, title, prompt, branch, base_branch, worktree_path, status,
		created_at, updated_at) VALUES (?, ?, 'title', 'prompt', 'branch', 'main', '/wt', 'awaiting_review',
		'2026-12-01 10:00:00', '2026-12-01 10:00:00')`, taskID, workspaceID)
	require.NoError(t, err)
	return taskID
}

func newKeyPointStore(handle *sql.DB) outbound.KeyPointStore {
	return persistence.NewKeyPointRepository(handle)
}

func TestKeyPointsSaveThenGet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)
	taskID := seedTask(t, handle)

	require.NoError(t, store.Save(ctx, taskID, "- Adds the login form\n- Wires the session", time.Now()))

	points, found, err := store.Get(ctx, taskID)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "- Adds the login form\n- Wires the session", points)
}

func TestKeyPointsSaveReplacesThePreviousPoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)
	taskID := seedTask(t, handle)
	require.NoError(t, store.Save(ctx, taskID, "- first finish", time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)))

	require.NoError(t, store.Save(ctx, taskID, "- second finish", time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)))

	points, found, err := store.Get(ctx, taskID)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "- second finish", points)
	var rows int
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT COUNT(*) FROM task_key_points WHERE task_id = ?`, taskID).Scan(&rows))
	assert.Equal(t, 1, rows, "one row per task")
}

func TestKeyPointsStoreTheTimestampAsText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)
	taskID := seedTask(t, handle)

	require.NoError(t, store.Save(ctx, taskID, "- point", time.Date(2026, 12, 15, 9, 30, 5, 0, time.UTC)))

	var updated string
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT updated_at FROM task_key_points WHERE task_id = ?`, taskID).Scan(&updated))
	assert.Equal(t, "2026-12-15 09:30:05", updated)
}

func TestKeyPointsGetWithoutSavedPointsIsNotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)
	taskID := seedTask(t, handle)

	points, found, err := store.Get(ctx, taskID)
	require.NoError(t, err)
	assert.False(t, found)
	assert.Empty(t, points)
}

func TestKeyPointsSaveForAnUnknownTaskFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)

	require.Error(t, store.Save(ctx, uuid.NewString(), "- point", time.Now()))
}

func TestKeyPointsDeleteRemovesThePoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)
	taskID := seedTask(t, handle)
	require.NoError(t, store.Save(ctx, taskID, "- first finish", time.Now()))

	require.NoError(t, store.Delete(ctx, taskID))

	_, found, err := store.Get(ctx, taskID)
	require.NoError(t, err)
	assert.False(t, found, "the deleted points must not be read back")
	var rows int
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT COUNT(*) FROM task_key_points WHERE task_id = ?`, taskID).Scan(&rows))
	assert.Equal(t, 0, rows)
	require.NoError(t, store.Delete(ctx, taskID), "deleting again is idempotent")
}

// Deleting the points of a task that has none, or that does not exist, is not an error: a capture clears the points
// before it runs, whether or not the task has any.
func TestKeyPointsDeleteWithNothingSavedIsNotAnError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)

	require.NoError(t, store.Delete(ctx, uuid.NewString()))
	require.NoError(t, store.Delete(ctx, seedTask(t, handle)))
}

func TestKeyPointsAreDeletedWithTheTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	handle := dbtest.New(t)
	store := newKeyPointStore(handle)
	taskID := seedTask(t, handle)
	require.NoError(t, store.Save(ctx, taskID, "- point", time.Now()))

	_, err := handle.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, taskID)
	require.NoError(t, err)

	points, found, err := store.Get(ctx, taskID)
	require.NoError(t, err)
	assert.False(t, found, "the points of a deleted task are gone")
	assert.Empty(t, points)
	var rows int
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT COUNT(*) FROM task_key_points`).Scan(&rows))
	assert.Equal(t, 0, rows)
}
