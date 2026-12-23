package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// discardRemoteFixture is a remote task that was never synced to this PC, with the worktree the node created for it.
func discardRemoteFixture(t *testing.T) (models.Task, *application.DiscardTask, *fakeWorktree, *fakeRepository) {
	t.Helper()
	task := remoteTask(models.StatusAwaitingReview)
	task.WorktreePath = "/wt/demo/task-1"
	repo := newFakeRepository(task)
	lifecycle, _ := newLifecycle(repo)
	results := &fakeNodeResults{}
	lifecycle.SetNodeResults(results)
	worktrees := &fakeWorktree{}
	return task, application.NewDiscardTask(lifecycle, worktrees, &fakeRuntime{}), worktrees, repo
}

// Discarding a remote task whose result the master does not hold removes its worktree on the node, not on this PC: the
// folder was created there, so this PC has nothing to remove.
func TestDiscardOfANeverSyncedRemoteTaskRemovesTheNodeWorktree(t *testing.T) {
	t.Parallel()
	task, discard, worktrees, _ := discardRemoteFixture(t)

	err := discard.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{syncNode + "|/wt/demo/task-1"}, worktrees.removeNodes, "the node removes its worktree")
	assert.Empty(t, worktrees.removed, "this PC removes nothing for a remote task")
}

// A node that is offline keeps its folder, but the discard still completes: the removal is best effort, and the log
// names the folder that stays on the node. The task is recorded as discarded.
func TestDiscardOfANeverSyncedRemoteTaskSucceedsWhileTheNodeIsOffline(t *testing.T) {
	t.Parallel()
	task, discard, worktrees, repo := discardRemoteFixture(t)
	worktrees.nodeRemoveErr = werrors.ErrNodeNotReady

	err := discard.Execute(context.Background(), task.ID)

	require.NoError(t, err, "an offline node does not block the discard")
	assert.Equal(t, []string{syncNode + "|/wt/demo/task-1"}, worktrees.removeNodes, "the removal was attempted")
	assert.Equal(t, models.StatusDiscarded, repo.tasks[task.ID].Status)
}

// A remote task that never got a worktree (it failed before its folder was made) asks the node for nothing.
func TestDiscardOfARemoteTaskWithoutAWorktreeAsksTheNodeForNothing(t *testing.T) {
	t.Parallel()
	task, _, worktrees, _ := discardRemoteFixture(t)
	task.WorktreePath = ""
	repo := newFakeRepository(task)
	lifecycle, _ := newLifecycle(repo)
	lifecycle.SetNodeResults(&fakeNodeResults{})
	discard := application.NewDiscardTask(lifecycle, worktrees, &fakeRuntime{})

	err := discard.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Empty(t, worktrees.removeNodes)
}
