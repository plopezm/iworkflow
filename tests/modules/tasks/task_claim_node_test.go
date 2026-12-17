package tasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task that became remote after it was loaded is not claimed for a local start: the claim changes nothing and the
// task stays in backlog with its plan untouched.
func TestClaimForStartRefusesATaskThatBecameRemote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/claim-remote")
	task := newTask(t, workspaceID, "remota", models.StatusBacklog)
	insertTask(t, repo, task)
	_, err := repo.DB.ExecContext(ctx, "UPDATE tasks SET node_id = ? WHERE id = ?", "node-ana", task.ID.String())
	require.NoError(t, err)

	claimed, err := repo.Tasks.ClaimForStart(ctx, task.ID, "iwf/remota-otra", "/wt/remota-otra", "main")
	require.NoError(t, err)
	assert.False(t, claimed, "a task that runs on a node must never be claimed for a local start")

	after := found(t, repo, task.ID)
	assert.Equal(t, models.StatusBacklog, after.Status)
	assert.Equal(t, task.Branch, after.Branch)
	assert.Equal(t, task.WorktreePath, after.WorktreePath)
	assert.Equal(t, "node-ana", after.NodeID)
}

// A legacy backlog task whose node column is NULL (this PC) is still claimed.
func TestClaimForStartStillClaimsALegacyLocalTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/claim-legacy")
	task := newTask(t, workspaceID, "heredada", models.StatusBacklog)
	insertTask(t, repo, task)
	_, err := repo.DB.ExecContext(ctx, "UPDATE tasks SET node_id = NULL WHERE id = ?", task.ID.String())
	require.NoError(t, err)

	claimed, err := repo.Tasks.ClaimForStart(ctx, task.ID, "iwf/heredada-otra", "/wt/heredada-otra", "main")
	require.NoError(t, err)
	assert.True(t, claimed)
	after := found(t, repo, task.ID)
	assert.Equal(t, models.StatusStarting, after.Status)
	assert.Equal(t, "iwf/heredada-otra", after.Branch)
}
