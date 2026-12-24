package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// Every sync asks the node to commit its pending work before the master copies the branch, then removes the worktree at the
// head the copy holds. The commit comes first, so the copy holds the work the node finished last.
func TestNodeResultSyncCommitsThenFetchesThenRemoves(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.node.pending = true

	require.NoError(t, f.useCase().Sync(context.Background(), f.task))

	assert.Equal(t, []string{"commit", "fetch", "remove"}, f.node.trace.steps)
	assert.Equal(t, []string{"pi: " + f.task.Title}, f.node.commitMsgs, "the commit carries the message the finish gives")
	assert.Equal(t, []string{syncNode + "|" + f.task.WorktreePath + "|" + f.task.Branch + "|abc123"}, f.node.removals)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared)
}

// A node with nothing pending commits nothing, which is not an error: the sync goes on to the copy and the removal.
func TestNodeResultSyncWithNothingPendingOnTheNodeStillSyncs(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)

	require.NoError(t, f.useCase().Sync(context.Background(), f.task))

	assert.Equal(t, []string{"commit", "fetch", "remove"}, f.node.trace.steps)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared)
}

// A commit the node refuses keeps the task pending: nothing is copied and nothing is removed.
func TestNodeResultSyncCommitFailureKeepsTheTaskPending(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.node.commitErr = werrors.ErrNodeNotReady

	err := f.useCase().Sync(context.Background(), f.task)

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, f.results.fetched, "nothing is copied when the commit fails")
	assert.Empty(t, f.node.removals)
	assert.Empty(t, f.state.cleared, "the task stays pending")
}

// The node gets work after its commit (an edit between the commit and the copy): its removal is refused as dirty, the task
// stays pending, and the retry commits the new work first, so the removal goes through at the head that holds it.
func TestNodeResultSyncRetryCommitsWorkThatArrivedAfterTheFirstCommit(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.results.onFetch = func() { f.node.pending = true }
	useCase := f.useCase()

	err := useCase.Sync(context.Background(), f.task)

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "the node refuses to remove a worktree that holds work")
	assert.Empty(t, f.node.removals)
	assert.Empty(t, f.state.cleared, "the task stays pending")

	f.results.onFetch = nil
	require.NoError(t, useCase.Sync(context.Background(), f.task), "the retry commits the late work and then syncs")

	assert.Equal(t, []string{"commit", "fetch", "commit", "fetch", "remove"}, f.node.trace.steps)
	assert.Len(t, f.node.removals, 1)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared)
}

// The node lost the task branch but kept the worktree: when the master holds the copy, the removal goes ahead confirmed at
// the head the master holds. The node checks that its worktree is that commit before it removes it.
func TestNodeResultSyncOfAWorktreeWhoseBranchIsGoneRemovesItAtTheHeldHead(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	ref, err := outbound.NodeResultRef(syncNode, f.task.ID.String())
	require.NoError(t, err)
	f.results.held = []string{ref}
	f.results.resultHead = "held-head"
	f.results.fetchErr = fmt.Errorf("el nodo no tiene la rama: %w", outbound.ErrNodeBranchGone)

	require.NoError(t, f.useCase().Sync(context.Background(), f.task))

	assert.Equal(t, []string{syncNode + "|" + f.task.WorktreePath + "|" + f.task.Branch + "|held-head"}, f.node.removals)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared)
}

// A branch the node lost, with no master copy, is not synced: the worktree may hold the only copy of the work.
func TestNodeResultSyncOfAWorktreeWhoseBranchIsGoneWithoutTheMasterCopyStaysPending(t *testing.T) {
	f := newSyncFixture(models.StatusAwaitingReview)
	f.results.fetchErr = fmt.Errorf("el nodo no tiene la rama: %w", outbound.ErrNodeBranchGone)

	err := f.useCase().Sync(context.Background(), f.task)

	assert.ErrorIs(t, err, outbound.ErrNodeBranchGone)
	assert.Empty(t, f.node.removals)
	assert.Empty(t, f.state.cleared, "the task stays pending")
}

// A resume and a sync of one task never interleave: the sync waits until the resume has started the agent, and then it
// finds the task no longer awaiting its sync and leaves the worktree alone.
func TestSyncWaitsForAResumeInFlightAndLeavesTheResumedWorktree(t *testing.T) {
	f := newSyncFixture(models.StatusInterrupted)
	runtime := newResumeRuntime()
	runtime.startEntered = make(chan struct{}, 1)
	runtime.startGate = make(chan struct{})
	resume := application.NewResumeTask(f.lifecycle, f.node, runtime, &fakeLaunchSettings{options: models.LaunchOptions{Runtime: chosenAgent()}}, &resumeSink{}, relatedPrepare())
	f.lifecycle.SetNodeResults(f.results)

	resumed := make(chan error, 1)
	go func() { resumed <- resume.Execute(context.Background(), f.task.ID) }()
	<-runtime.startEntered

	synced := make(chan error, 1)
	go func() { synced <- f.useCase().Sync(context.Background(), f.task) }()
	select {
	case err := <-synced:
		t.Fatalf("the sync ran while the resume was starting the agent: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(runtime.startGate)

	require.NoError(t, <-resumed)
	require.NoError(t, <-synced)
	assert.Empty(t, f.node.commits, "the sync does not commit in the worktree of the resumed task")
	assert.Empty(t, f.results.fetched, "the sync does not copy the resumed branch")
	assert.Empty(t, f.node.removals, "the sync leaves the worktree of the resumed task")
	assert.Empty(t, f.state.cleared)
}

// Resuming a remote task makes its node worktree live again, so the master copy of its result is released before the agent
// starts: a task resumed and finished again is not synced until its next sync completes.
func TestResumeReleasesTheResultRefBeforeTheAgentStarts(t *testing.T) {
	f, ref := syncedRemoteFixture(t)
	resumeFixtureTask(f, models.StatusInterrupted)
	runtime := newResumeRuntime()

	require.NoError(t, resumeWith(f, runtime).Execute(context.Background(), f.task.ID))

	assert.Equal(t, []string{"/repos/demo|" + ref}, f.results.released)
	require.Len(t, runtime.started, 1, "the agent starts once the copy is released")
}

// A resume whose agent does not start leaves the task stopped. The copy was released before the start, and the next sync
// of the task copies it again.
func TestResumeFailingToStartLeavesTheTaskStopped(t *testing.T) {
	f, _ := syncedRemoteFixture(t)
	resumeFixtureTask(f, models.StatusInterrupted)
	runtime := newResumeRuntime()
	runtime.startErrs = map[models.TaskID]error{f.task.ID: errors.New("start failed")}

	require.Error(t, resumeWith(f, runtime).Execute(context.Background(), f.task.ID))

	assert.Equal(t, models.StatusInterrupted, f.repo.tasks[f.task.ID].Status)
}

// A task resumed on its node and then finished while the node is unreachable has no copy the merge may use: the resume
// released the old copy, the finish could not sync the new one, so the merge is refused as not synced and changes nothing.
func TestResumeThenFinishWithTheNodeDownRefusesTheMergeAsNotSynced(t *testing.T) {
	f, _ := syncedRemoteFixture(t)
	resumeFixtureTask(f, models.StatusInterrupted)
	require.NoError(t, resumeWith(f, newResumeRuntime()).Execute(context.Background(), f.task.ID))
	f.results.fetchErr = werrors.ErrNodeNotReady

	require.NoError(t, finishWithResultSync(f, &fakeRuntime{}).Execute(context.Background(), f.task.ID))
	assert.Equal(t, models.StatusAwaitingReview, f.repo.tasks[f.task.ID].Status)

	synced, err := f.lifecycle.NodeResultSynced(context.Background(), f.repo.tasks[f.task.ID])
	require.NoError(t, err)
	assert.False(t, synced, "the task is not synced while its new head is not copied")
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{}}
	_, err = application.NewMergeTask(f.lifecycle, worktrees, nil, nil).Execute(context.Background(), f.task.ID)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, worktrees.calls, "nothing is pinned or merged from the stale copy")
	assert.Equal(t, models.StatusAwaitingReview, f.repo.tasks[f.task.ID].Status)
}

// After the resume and the finish, the next sync copies the new head, and the merge integrates that copy.
func TestResumeThenFinishThenSyncMergesTheNewHead(t *testing.T) {
	f, ref := syncedRemoteFixture(t)
	resumeFixtureTask(f, models.StatusInterrupted)
	require.NoError(t, resumeWith(f, newResumeRuntime()).Execute(context.Background(), f.task.ID))
	f.results.head = "new-head"
	f.results.resultHead = "new-head"

	require.NoError(t, finishWithResultSync(f, &fakeRuntime{}).Execute(context.Background(), f.task.ID))

	require.Len(t, f.results.fetched, 1, "the finish copies the new head")
	require.Equal(t, models.StatusAwaitingReview, f.repo.tasks[f.task.ID].Status)
	worktrees := &routeRecorder{fakeWorktree: &fakeWorktree{}}
	outcome, err := application.NewMergeTask(f.lifecycle, worktrees, nil, nil).Execute(context.Background(), f.task.ID)
	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, []string{"pin||" + ref, "merge||" + ref}, worktrees.calls, "the merge reads the copy of the new head")
	assert.Equal(t, models.StatusMerged, f.repo.tasks[f.task.ID].Status)
}

// A multi-project remote task merges only when every repository holds its result: with the copy of one repository missing,
// nothing is pinned or merged, and the task keeps awaiting review.
func TestMergeContainerOfARemoteTaskWithAMissingRepoResultMergesNothing(t *testing.T) {
	task, repo, projects, worktrees := containerMergeFixture(t)
	task.NodeID = syncNode
	repo.tasks[task.ID] = task
	ref, err := outbound.NodeResultRef(syncNode, task.ID.String())
	require.NoError(t, err)
	results := &fakeNodeResults{held: []string{ref}, absent: map[string]bool{"/repos/api": true}}
	lifecycle := multiProjectLifecycle(repo, projects)
	lifecycle.SetNodeResults(results)

	_, err = application.NewMergeTask(lifecycle, worktrees, nil, nil).Execute(context.Background(), task.ID)

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, worktrees.pinned, "no repository is pinned")
	assert.Empty(t, worktrees.merged, "no repository is merged")
	assert.Equal(t, models.StatusAwaitingReview, repo.tasks[task.ID].Status)
}

// Releasing the results of a multi-project remote task goes on past a repository whose release fails: the others are released
// at once, the failure is returned, and the retry releases what is left.
func TestReleaseNodeResultsGoesOnPastAFailingRepoAndRetriesWhatIsLeft(t *testing.T) {
	task, repo, projects, _ := containerMergeFixture(t)
	task.NodeID = syncNode
	repo.tasks[task.ID] = task
	ref, err := outbound.NodeResultRef(syncNode, task.ID.String())
	require.NoError(t, err)
	results := &fakeNodeResults{held: []string{ref}, releaseErrs: map[string]error{"/repos/api": errors.New("release refused")}}
	lifecycle := multiProjectLifecycle(repo, projects)
	lifecycle.SetNodeResults(results)

	require.Error(t, lifecycle.ReleaseNodeResults(context.Background(), task))
	assert.Equal(t, []string{"/repos/demo|" + ref, "/repos/web|" + ref}, results.released, "the repositories after the failing one are released too")

	require.NoError(t, lifecycle.ReleaseNodeResults(context.Background(), task), "the retry succeeds")
	assert.Contains(t, results.released, "/repos/api|"+ref)
	assert.Empty(t, results.held, "every repository is released once the retry is done")
}

// resumeFixtureTask sets the task of a sync fixture to the status the user leaves it in before a resume.
func resumeFixtureTask(f *syncFixture, status models.TaskStatus) {
	task := f.repo.tasks[f.task.ID]
	task.Status = status
	f.repo.tasks[f.task.ID] = task
}

// relatedPrepare is the related-projects step of a resume that has no related project to read.
func relatedPrepare() *application.PrepareRelatedLaunch {
	return application.NewPrepareRelatedLaunch(application.NewListTaskRelatedProjects(newFakeRelatedProjects(), relatedWorkspaces()), &fakeRelatedProbe{})
}

// resumeWith resumes the task of a sync fixture on the given runtime, in the node worktree of the fixture.
func resumeWith(f *syncFixture, runtime *resumeRuntime) *application.ResumeTask {
	return application.NewResumeTask(f.lifecycle, f.node, runtime, &fakeLaunchSettings{options: models.LaunchOptions{Runtime: chosenAgent()}}, &resumeSink{}, relatedPrepare())
}
