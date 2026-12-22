package application_test

import (
	"context"
	"testing"
	"time"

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
	state := newFakeResultState(task)
	lifecycle, _ := newLifecycle(syncRepo{fakeRepository: repo, state: state})
	trace := &syncTrace{}
	return &syncFixture{
		task:      task,
		repo:      repo,
		node:      &fakeNodeWorktree{exists: true, trace: trace},
		results:   &fakeNodeResults{head: "abc123", resultHead: "abc123", trace: trace},
		state:     state,
		lifecycle: lifecycle,
	}
}

func (f *syncFixture) useCase() *application.NodeResultSync {
	return application.NewNodeResultSync(f.lifecycle, f.node, f.results, f.state, clock)
}

// resume moves the task to running in the repository, as a resume does. The pending mark is left stale on purpose: the
// status alone must keep the sync away from the node worktree.
func (f *syncFixture) resume() {
	task := f.repo.tasks[f.task.ID]
	task.Status = models.StatusRunning
	f.repo.tasks[f.task.ID] = task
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
	f.state.track(running)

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
	f.repo.tasks[second.ID] = second
	f.state.track(second)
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

// The task is listed while it awaits review, and the user resumes it between the listing and the removal of its node
// worktree. The sweep must not remove the worktree the resumed task works in: the removal is skipped, nothing is
// cleared, and the task is not counted as synced.
func TestNodeResultSyncSweepDoesNotRemoveTheWorktreeOfATaskResumedAfterListing(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.results.onFetch = f.resume

	synced, err := f.useCase().Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 0, synced, "a task the user resumed is not synced")
	assert.Empty(t, f.node.removals, "the node keeps the worktree the resumed task works in")
	assert.Empty(t, f.state.cleared, "the pending state of the resumed task is left alone")
}

// Two syncs of one task at once (the finish and a sweep) run the fetch and the removal once: the second waits for the
// first, and then finds the worktree gone and the copy held. The second fetch must not start while the first is in
// flight; the window is what the test waits for before it lets the first finish.
func TestNodeResultSyncConcurrentSyncsOfOneTaskRunTheFetchAndRemoveOnce(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	entered := make(chan struct{}, 2)
	gate := make(chan struct{})
	f.results.onFetch = func() {
		entered <- struct{}{}
		<-gate
	}
	useCase := f.useCase()

	first := make(chan error, 1)
	go func() { first <- useCase.Sync(context.Background(), f.task) }()
	<-entered
	second := make(chan error, 1)
	go func() { second <- useCase.Sync(context.Background(), f.task) }()
	select {
	case <-entered:
		t.Error("the second sync started its fetch while the first one was in flight")
	case <-time.After(100 * time.Millisecond):
	}
	close(gate)

	require.NoError(t, <-first)
	require.NoError(t, <-second)
	assert.Len(t, f.results.fetched, 1, "the branch is fetched once")
	assert.Len(t, f.node.removals, 1, "the node worktree is removed once")
}
