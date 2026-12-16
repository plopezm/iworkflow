package tasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The version of the migration that precedes add_task_node_id (create_relay_nodes).
const nodeColumnPreviousVersion int64 = 20261216100000

// hasTaskColumn reports whether the tasks table has the column.
func hasTaskColumn(t *testing.T, repo *Repo, column string) bool {
	t.Helper()
	var count int
	require.NoError(t, repo.DB.QueryRow("SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = ?", column).Scan(&count))
	return count == 1
}

// The node migration must revert and re-apply on its own, without touching the columns before it.
func TestTaskNodeMigrationDownAndUpAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	provider := migrationProvider(t, repo.DB)
	require.True(t, hasTaskColumn(t, repo, "node_id"), "Up must add the column")

	_, err := provider.DownTo(ctx, nodeColumnPreviousVersion)
	require.NoError(t, err)
	require.False(t, hasTaskColumn(t, repo, "node_id"), "Down must drop the column")
	require.True(t, hasTaskColumn(t, repo, "view_mode"), "Down must not touch the columns before it")

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.True(t, hasTaskColumn(t, repo, "node_id"), "Up must add the column again")
}

// A task keeps the node it was created for, and a task created for this PC reads back as this PC.
func TestTaskNodeRoundTrip(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/node-roundtrip")
	remote := newTask(t, workspaceID, "remota", models.StatusBacklog)
	remote.NodeID = "node-1"
	insertTask(t, repo, remote)
	local := newTask(t, workspaceID, "local", models.StatusBacklog)
	insertTask(t, repo, local)

	assert.Equal(t, "node-1", found(t, repo, remote.ID).NodeID)
	assert.Empty(t, found(t, repo, local.ID).NodeID)
}

// A row written before the column existed holds NULL, and reads as this PC.
func TestLegacyTaskWithoutNodeReadsAsLocal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/node-legacy")
	task := newTask(t, workspaceID, "heredada", models.StatusBacklog)
	insertTask(t, repo, task)
	_, err := repo.DB.ExecContext(ctx, "UPDATE tasks SET node_id = NULL WHERE id = ?", task.ID.String())
	require.NoError(t, err)

	assert.Empty(t, found(t, repo, task.ID).NodeID)
}

// The node is written only while the task is in backlog, as the other details are.
func TestSetNodeIfBacklogOnlyInBacklog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/node-set")
	backlog := newTask(t, workspaceID, "backlog", models.StatusBacklog)
	insertTask(t, repo, backlog)
	running := newTask(t, workspaceID, "running", models.StatusRunning)
	insertTask(t, repo, running)

	updated, err := repo.Tasks.SetNodeIfBacklog(ctx, backlog.ID, "node-1")
	require.NoError(t, err)
	assert.True(t, updated)
	assert.Equal(t, "node-1", found(t, repo, backlog.ID).NodeID)

	updated, err = repo.Tasks.SetNodeIfBacklog(ctx, running.ID, "node-1")
	require.NoError(t, err)
	assert.False(t, updated, "a running task keeps its node")
	assert.Empty(t, found(t, repo, running.ID).NodeID)

	updated, err = repo.Tasks.SetNodeIfBacklog(ctx, backlog.ID, "")
	require.NoError(t, err)
	assert.True(t, updated)
	assert.Empty(t, found(t, repo, backlog.ID).NodeID, "an empty node means this PC")
}
