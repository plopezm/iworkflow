package app

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A task that runs on an irelay node has a terminal target that names the node, although it has no worktree on this PC:
// the terminal module routes the open to the node.
func TestTaskTargetNamesTheNodeOfARemoteTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := createTask(t, application, workspace)
	stored, err := application.tasks.Lifecycle.Repository().SetNodeIfBacklog(ctx, task.ID, "node-ana")
	require.NoError(t, err)
	require.True(t, stored)
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	target, err := taskTargets(application.tasks.Get)(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, "node-ana", target.NodeID)
	assert.Equal(t, workspaceUUID(t, workspace), target.WorkspaceID)
	assert.Empty(t, target.Path, "the worktree of a remote task is not on this PC")
}
