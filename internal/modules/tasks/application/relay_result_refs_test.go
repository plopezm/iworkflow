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

// routeRecorder is the worktree of a use case test: it records the node each call carried and the branch it compared,
// as "op|node|branch", and answers as the fake underneath.
type routeRecorder struct {
	*fakeWorktree
	calls []string
}

func (r *routeRecorder) Exists(ctx context.Context, path string) (bool, error) {
	r.calls = append(r.calls, "exists|"+outbound.WorktreeNodeOf(ctx))
	return r.fakeWorktree.Exists(ctx, path)
}

func (r *routeRecorder) DiffLive(ctx context.Context, worktree string, base string) (models.TaskDiff, error) {
	r.calls = append(r.calls, "live|"+outbound.WorktreeNodeOf(ctx))
	return r.fakeWorktree.DiffLive(ctx, worktree, base)
}

func (r *routeRecorder) DiffCommitted(ctx context.Context, worktree string, base string) (models.TaskDiff, error) {
	r.calls = append(r.calls, "committed|"+outbound.WorktreeNodeOf(ctx))
	return r.fakeWorktree.DiffCommitted(ctx, worktree, base)
}

func (r *routeRecorder) Diff(ctx context.Context, repo string, base string, branch string) (models.TaskDiff, error) {
	r.calls = append(r.calls, "diff|"+outbound.WorktreeNodeOf(ctx)+"|"+branch)
	return r.fakeWorktree.Diff(ctx, repo, base, branch)
}

func (r *routeRecorder) PinRange(ctx context.Context, repo string, base string, branch string, pinRef string) (models.DiffRange, error) {
	r.calls = append(r.calls, "pin|"+outbound.WorktreeNodeOf(ctx)+"|"+branch)
	return r.fakeWorktree.PinRange(ctx, repo, base, branch, pinRef)
}

func (r *routeRecorder) Merge(ctx context.Context, repo string, base string, branch string, message string) (models.MergeOutcome, error) {
	r.calls = append(r.calls, "merge|"+outbound.WorktreeNodeOf(ctx)+"|"+branch)
	return r.fakeWorktree.Merge(ctx, repo, base, branch, message)
}

// syncedRemoteFixture is a remote task awaiting review whose result the master holds under its result ref. It returns
// the fixture and that ref.
func syncedRemoteFixture(t *testing.T) (*syncFixture, string) {
	t.Helper()
	f := newSyncFixture(models.StatusAwaitingReview)
	ref, err := outbound.NodeResultRef(syncNode, f.task.ID.String())
	require.NoError(t, err)
	f.results.held = []string{ref}
	f.lifecycle.SetNodeResults(f.results)
	return f, ref
}

// A synced remote task is merged on the node-side route: the master integrates its result ref, not the task branch that
// lives on the node, and its result ref is released once the task is merged.
func TestMergeOfASyncedRemoteTaskIntegratesItsResultRefAndReleasesIt(t *testing.T) {
	f, ref := syncedRemoteFixture(t)
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{}}

	outcome, err := application.NewMergeTask(f.lifecycle, worktrees, nil, nil).Execute(context.Background(), f.task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	// The master copy is merged on this PC: its calls carry no node, so a node that is disabled or removed never blocks them.
	assert.Equal(t, []string{"pin||" + ref, "merge||" + ref}, worktrees.calls)
	assert.Equal(t, []string{"/repos/demo|" + ref}, f.results.released, "the merged task leaves no result ref behind")
	assert.Equal(t, models.StatusMerged, f.repo.tasks[f.task.ID].Status)
}

// A remote task whose result the master does not hold yet is not merged: the merge fails as not ready before anything
// is pinned or merged, and the task keeps awaiting review.
func TestMergeOfARemoteTaskWithoutItsSyncedResultFailsBeforeAnySideEffect(t *testing.T) {
	f, _ := syncedRemoteFixture(t)
	f.results.held = nil
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{}}

	_, err := application.NewMergeTask(f.lifecycle, worktrees, nil, nil).Execute(context.Background(), f.task.ID)

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, worktrees.calls, "nothing is pinned or merged before the result is synced")
	assert.Empty(t, f.results.released)
	assert.Equal(t, models.StatusAwaitingReview, f.repo.tasks[f.task.ID].Status)
}

// Discarding a synced remote task releases its result ref, after its worktrees are removed.
func TestDiscardOfASyncedRemoteTaskReleasesItsResultRef(t *testing.T) {
	f, ref := syncedRemoteFixture(t)
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{}}

	err := application.NewDiscardTask(f.lifecycle, worktrees, &fakeRuntime{}).Execute(context.Background(), f.task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{"/repos/demo|" + ref}, f.results.released, "the discarded task leaves no result ref behind")
	assert.Equal(t, models.StatusDiscarded, f.repo.tasks[f.task.ID].Status)
}

// The diff of a finished remote task whose result the master holds is the master's copy: the node is not asked anything,
// so the review works while the node is offline. The node task branch is never compared on this PC.
func TestDiffOfASyncedRemoteTaskDiffsItsResultRefWithoutAskingTheNode(t *testing.T) {
	f, ref := syncedRemoteFixture(t)
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{existsErr: werrors.ErrNodeNotReady}}

	diff, err := application.NewGetTaskDiff(f.lifecycle, worktrees).Execute(context.Background(), f.task.ID)

	require.NoError(t, err, "a node that cannot be reached does not block the review of a result the master holds")
	assert.Equal(t, "committed", diff.Patch)
	// The diff is read from the master copy with no node in its context: the node is never resolved for it.
	assert.Equal(t, []string{"diff||" + ref}, worktrees.calls)
}

// A task that runs again after its result was synced (resumed in its node worktree) is read live from the node: the
// master copy is only the answer of a finished task.
func TestDiffOfAResumedRemoteTaskReadsItsNodeWorktree(t *testing.T) {
	f, _ := syncedRemoteFixture(t)
	task := f.repo.tasks[f.task.ID]
	task.Status = models.StatusRunning
	f.repo.tasks[f.task.ID] = task
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{exists: true}}

	_, err := application.NewGetTaskDiff(f.lifecycle, worktrees).Execute(context.Background(), f.task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{"exists|" + syncNode, "live|" + syncNode}, worktrees.calls)
}

// A local task is merged exactly as before: no node is carried, its own branch is merged, and nothing is released even
// when a result store is wired.
func TestMergeOfALocalTaskIsUnchangedWithResultsWired(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.task.NodeID = ""
	f.repo = newFakeRepository(f.task)
	lifecycle, _ := newLifecycle(f.repo)
	lifecycle.SetNodeResults(f.results)
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{}}

	outcome, err := application.NewMergeTask(lifecycle, worktrees, nil, nil).Execute(context.Background(), f.task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, []string{"pin||" + f.task.Branch, "merge||" + f.task.Branch}, worktrees.calls)
	assert.Empty(t, f.results.released)
	assert.Empty(t, f.results.held, "a local task never asks the master for a node result")
}

// The committed diff of a synced remote task follows the same route as the diff: the master copy, without the node.
func TestCommittedDiffOfASyncedRemoteTaskDiffsItsResultRefWithoutAskingTheNode(t *testing.T) {
	f, ref := syncedRemoteFixture(t)
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{existsErr: werrors.ErrNodeNotReady}}

	_, err := application.NewGetTaskCommittedDiff(f.lifecycle, worktrees).Execute(context.Background(), f.task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{"diff||" + ref}, worktrees.calls)
}
