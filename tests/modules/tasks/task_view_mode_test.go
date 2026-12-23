package tasks_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/modules/tasks/domain/models"
)

// previousViewModeVersion is the migration that precedes add_task_view_mode (20261128100000).
const previousViewModeVersion int64 = 20261123100000

// viewModeColumnVersion is the migration that adds the column (20261128100000): the last one before the mode follows the default.
const viewModeColumnVersion int64 = 20261128100000

func migrationProvider(t *testing.T, handle *sql.DB) *goose.Provider {
	t.Helper()
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	return provider
}

func hasViewModeColumn(t *testing.T, handle *sql.DB) bool {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow("SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = 'view_mode'").Scan(&count))
	return count == 1
}

// A task stored with a view mode reads back the same mode, for both modes.
func TestTaskViewModeRoundTripsChatAndTerminal(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/view-mode")

	for _, mode := range []models.AgentViewMode{models.AgentViewModeChat, models.AgentViewModeTerminal} {
		task := newTask(t, workspaceID, "modo-"+mode.String(), models.StatusBacklog)
		task.ViewMode = mode
		insertTask(t, repo, task)

		assert.Equal(t, mode, found(t, repo, task.ID).ViewMode, "stored mode %s", mode)
	}
}

// An old row, stored before the column existed, follows the default agent mode: it has no mode of its own.
func TestTaskViewModeOfAnOldRowFollowsTheDefault(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	provider := migrationProvider(t, repo.DB)
	_, err := provider.DownTo(ctx, previousViewModeVersion)
	require.NoError(t, err)
	require.False(t, hasViewModeColumn(t, repo.DB))

	workspaceID := insertWorkspace(t, repo.DB, "/ws/old-row")
	id, err := models.NewTaskID()
	require.NoError(t, err)
	_, err = repo.DB.ExecContext(ctx,
		`INSERT INTO tasks (id, workspace_id, title, prompt, branch, base_branch, worktree_path, status, created_at, updated_at)
		 VALUES (?, ?, 'antigua', 'prompt', 'iwf/antigua', 'main', '/wt/antigua', 'backlog', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`,
		id.String(), workspaceID)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	assert.Empty(t, found(t, repo, id).ViewMode)
}

// A damaged stored value follows the default instead of failing the read.
func TestTaskViewModeOfADamagedValueFollowsTheDefault(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/damaged")
	task := newTask(t, workspaceID, "dañada", models.StatusBacklog)
	task.ViewMode = models.AgentViewModeTerminal
	insertTask(t, repo, task)

	_, err := repo.DB.ExecContext(ctx, "UPDATE tasks SET view_mode = 'tmux' WHERE id = ?", task.ID.String())
	require.NoError(t, err)

	assert.Empty(t, found(t, repo, task.ID).ViewMode)
}

// The modes copied into the tasks before they could be chosen are dropped, so every existing task follows the default.
func TestTaskViewModeMigrationDropsTheCopiedModes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	provider := migrationProvider(t, repo.DB)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/copied")
	task := newTask(t, workspaceID, "copiada", models.StatusBacklog)
	// The row is written while the schema is the current one: the rollback below drops the columns added after its target,
	// and the insert names all of them.
	insertTask(t, repo, task)
	_, err := provider.DownTo(ctx, viewModeColumnVersion)
	require.NoError(t, err)
	_, err = repo.DB.ExecContext(ctx, "UPDATE tasks SET view_mode = 'terminal' WHERE id = ?", task.ID.String())
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	assert.Empty(t, found(t, repo, task.ID).ViewMode)
}

// Editing a backlog task stores the mode chosen, and an empty choice makes it follow the default again.
func TestUpdateDetailsStoresTheViewMode(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/edit-mode")
	task := newTask(t, workspaceID, "editable", models.StatusBacklog)
	insertTask(t, repo, task)

	for _, mode := range []models.AgentViewMode{models.AgentViewModeTerminal, models.AgentViewModeChat, ""} {
		updated, err := repo.Tasks.UpdateDetailsIfBacklog(bg(), task.ID, "t", "p", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, mode)
		require.NoError(t, err)
		require.True(t, updated)
		assert.Equal(t, mode, found(t, repo, task.ID).ViewMode, "mode %q", mode)
	}
}

// The migration reverts and applies again, one step at a time, without touching the rest of the schema.
func TestTaskViewModeMigrationDownAndUpAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	provider := migrationProvider(t, repo.DB)
	require.True(t, hasViewModeColumn(t, repo.DB), "Up must add the column")

	_, err := provider.DownTo(ctx, previousViewModeVersion)
	require.NoError(t, err)
	require.False(t, hasViewModeColumn(t, repo.DB), "Down must drop the column")
	var statusColumns int
	require.NoError(t, repo.DB.QueryRow("SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = 'status'").Scan(&statusColumns))
	require.Equal(t, 1, statusColumns, "Down must not touch the other task columns")

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.True(t, hasViewModeColumn(t, repo.DB), "Up must add the column again")

	workspaceID := insertWorkspace(t, repo.DB, "/ws/again")
	task := newTask(t, workspaceID, "de-nuevo", models.StatusBacklog)
	insertTask(t, repo, task)
	assert.Empty(t, found(t, repo, task.ID).ViewMode, "a task has no mode of its own by default")
}
