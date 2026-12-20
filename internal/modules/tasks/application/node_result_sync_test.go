package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const syncNode string = "node-ana"

// remoteTask is a task that runs on the node syncNode, in the status given.
func remoteTask(status models.TaskStatus) models.Task {
	task := newTask(status)
	task.NodeID = syncNode
	return task
}

// syncFixture wires the node result sync over the fakes: the lifecycle of the task, the node worktree and the node
// results, and the pending state.
type syncFixture struct {
	task      models.Task
	repo      *fakeRepository
	node      *fakeNodeWorktree
	results   *fakeNodeResults
	state     *fakeResultState
	lifecycle *application.TaskLifecycle
}

func newSyncFixture(status models.TaskStatus) *syncFixture {
	task := remoteTask(status)
	repo := newFakeRepository(task)
	lifecycle, _ := newLifecycle(repo)
	return &syncFixture{
		task:      task,
		repo:      repo,
		node:      &fakeNodeWorktree{exists: true},
		results:   &fakeNodeResults{head: "abc123"},
		state:     newFakeResultState(task),
		lifecycle: lifecycle,
	}
}

func (f *syncFixture) useCase() *application.NodeResultSync {
	return application.NewNodeResultSync(f.lifecycle, f.node, f.results, f.state, clock)
}

// The master copies the node branch under its result ref first, then the node removes the worktree confirmed at the
// head the master holds. Both run on the node, and the pending state is cleared only after the cleanup.
func TestNodeResultSyncFetchesThenRemovesAtTheConfirmedHead(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)

	require.NoError(t, f.useCase().Sync(context.Background(), f.task))

	ref, err := outbound.NodeResultRef(syncNode, f.task.ID.String())
	require.NoError(t, err)
	assert.Equal(t, []string{syncNode + "|/repos/demo|" + f.task.WorktreePath + "|" + f.task.Branch + "|" + ref}, f.results.fetched)
	assert.Equal(t, []string{syncNode + "|" + f.task.WorktreePath + "|" + f.task.Branch + "|abc123"}, f.node.removals)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared)
}

// A failed fetch keeps the node worktree and the pending state: nothing is removed before the master holds the copy.
func TestNodeResultSyncFailedFetchKeepsTheNodeWorktreeAndThePendingState(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.results.fetchErr = werrors.ErrNodeNotReady

	err := f.useCase().Sync(context.Background(), f.task)

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, f.node.removals, "the node keeps its worktree until the master has the copy")
	assert.Empty(t, f.state.cleared, "the task stays pending")
}

// A worktree the node no longer has was removed by an earlier confirmed sync: the retry fetches nothing and clears
// the pending state.
func TestNodeResultSyncRetryAfterCleanupOnlyClearsThePendingState(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.node.exists = false
	ref, err := outbound.NodeResultRef(syncNode, f.task.ID.String())
	require.NoError(t, err)
	f.results.held = []string{ref}

	require.NoError(t, f.useCase().Sync(context.Background(), f.task))

	assert.Empty(t, f.results.fetched, "a removed worktree is not fetched again")
	assert.Empty(t, f.node.removals)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared)
}

// A node worktree that is gone is trusted as synced only when the master holds the copy. Without the copy the work is
// lost on the node, so the task stays pending and nothing is cleared.
func TestNodeResultSyncMissingWorktreeWithoutTheMasterCopyStaysPending(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.node.exists = false

	err := f.useCase().Sync(context.Background(), f.task)

	require.Error(t, err, "a missing worktree with no master copy is not a synced result")
	assert.Empty(t, f.node.removals)
	assert.Empty(t, f.state.cleared, "the task stays pending")
}

// A node that cannot tell whether its worktree exists keeps the task pending: the answer is never taken as gone.
func TestNodeResultSyncUnknownExistenceKeepsTheTaskPending(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.node.existsErr = werrors.ErrNodeNotReady

	err := f.useCase().Sync(context.Background(), f.task)

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, f.results.fetched)
	assert.Empty(t, f.state.cleared)
}

// The sweep syncs only the pending tasks that await review. A task that has moved on keeps its node worktree, because
// the user may still be working in it.
func TestNodeResultSyncSweepSkipsTasksThatLeftReview(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	running := remoteTask(models.StatusRunning)
	running.Branch = "iwf/other"
	f.state.pending[running.ID] = running

	synced, err := f.useCase().Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, synced)
	require.Len(t, f.node.removals, 1)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared, "only the task awaiting review is cleared")
}

// One failing task does not stop the sweep: the others are synced and the failure is reported.
func TestNodeResultSyncSweepContinuesAfterAFailure(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	second := remoteTask(models.StatusAwaitingReview)
	second.Branch = "iwf/second"
	second.WorktreePath = "/nodes/second"
	f.state.pending[second.ID] = second
	f.results.fetchErr = werrors.ErrNodeNotReady

	synced, err := f.useCase().Execute(context.Background())

	assert.Equal(t, 0, synced)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Len(t, f.results.fetched, 2, "the sweep tries every pending task")
}

// A failure listing the pending tasks is returned, and nothing is synced.
func TestNodeResultSyncSweepReportsAListingFailure(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.state.listErr = werrors.ErrNodeNotReady

	synced, err := f.useCase().Execute(context.Background())

	assert.Equal(t, 0, synced)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, f.results.fetched)
}
