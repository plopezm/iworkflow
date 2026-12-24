package tasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The claim applies only while the task still has the node the caller loaded it with. A task that became remote after it was
// loaded is refused for a local claim (the stale node, empty, is not the current one), and nothing changes.
func TestClaimForStartRefusesATaskThatBecameRemote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/claim-remote")
	task := newTask(t, workspaceID, "remota", models.StatusBacklog)
	insertTask(t, repo, task)
	changed, err := repo.Tasks.SetNodeIfBacklog(ctx, task.ID, "node-ana")
	require.NoError(t, err)
	require.True(t, changed, "the node is set the way the update use case sets it: only while the task is in backlog")

	claimed, err := repo.Tasks.ClaimForStart(ctx, task.ID, "", "iwf/remota-otra", "/wt/remota-otra", "main")
	require.NoError(t, err)
	assert.False(t, claimed, "a claim with the node the task had before it became remote must be refused")

	after := found(t, repo, task.ID)
	assert.Equal(t, models.StatusBacklog, after.Status)
	assert.Equal(t, task.Branch, after.Branch)
	assert.Equal(t, task.WorktreePath, after.WorktreePath)
	assert.Equal(t, "node-ana", after.NodeID)
}

// The claim of a remote task carries the node it was loaded with: the current node is claimed, a different one is refused,
// and a local claim of it is refused too.
func TestClaimForStartTakesARemoteTaskOnlyWithItsCurrentNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/claim-current-node")
	task := newTask(t, workspaceID, "con nodo", models.StatusBacklog)
	task.NodeID = "node-ana"
	insertTask(t, repo, task)

	stale, err := repo.Tasks.ClaimForStart(ctx, task.ID, "", "iwf/con-nodo-otra", "/wt/con-nodo-otra", "main")
	require.NoError(t, err)
	assert.False(t, stale, "a local claim never takes a task that runs on a node")
	wrong, err := repo.Tasks.ClaimForStart(ctx, task.ID, "node-bob", "iwf/con-nodo-otra", "/wt/con-nodo-otra", "main")
	require.NoError(t, err)
	assert.False(t, wrong, "a claim with another node never takes the task")
	assert.Equal(t, models.StatusBacklog, found(t, repo, task.ID).Status, "the refused claims change nothing")

	claimed, err := repo.Tasks.ClaimForStart(ctx, task.ID, "node-ana", "iwf/con-nodo", "/wt/con-nodo", "main")
	require.NoError(t, err)
	assert.True(t, claimed, "the claim with the node the task has is made")
	after := found(t, repo, task.ID)
	assert.Equal(t, models.StatusStarting, after.Status)
	assert.Equal(t, "iwf/con-nodo", after.Branch)
	assert.Equal(t, "node-ana", after.NodeID, "the claim keeps the node")
}

// A legacy backlog task whose node column is NULL (this PC) is still claimed with the empty node the start loads it with.
func TestClaimForStartStillClaimsALegacyLocalTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/ws/claim-legacy")
	task := newTask(t, workspaceID, "heredada", models.StatusBacklog)
	insertTask(t, repo, task)
	_, err := repo.DB.ExecContext(ctx, "UPDATE tasks SET node_id = NULL WHERE id = ?", task.ID.String())
	require.NoError(t, err)

	claimed, err := repo.Tasks.ClaimForStart(ctx, task.ID, "", "iwf/heredada-otra", "/wt/heredada-otra", "main")
	require.NoError(t, err)
	assert.True(t, claimed)
	after := found(t, repo, task.ID)
	assert.Equal(t, models.StatusStarting, after.Status)
	assert.Equal(t, "iwf/heredada-otra", after.Branch)
}
