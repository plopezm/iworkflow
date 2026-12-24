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

// finishWithResultSync wires FinishTask over the sync fixture and a node worktree that records its calls. The finish
// runs on the same fakes as the sync: the node commits, the master fetches, and the node removes.
func finishWithResultSync(f *syncFixture, runtime *fakeRuntime) *application.FinishTask {
	useCase := application.NewFinishTask(f.lifecycle, f.node, runtime, application.NewAttachmentCleanup(&fakeAttachments{}, &fakeStorage{}))
	useCase.SetResultSync(f.useCase())
	return useCase
}

// A finished remote task commits its work on the node, not on this PC; the master then takes the copy, the node
// removes its worktree confirmed at that head, and the pending state is cleared.
func TestFinishRemoteTaskCommitsOnTheNodeThenSyncs(t *testing.T) {
	f := newSyncFixture(models.StatusIdle)
	runtime := &fakeRuntime{}

	require.NoError(t, finishWithResultSync(f, runtime).Execute(context.Background(), f.task.ID))

	// The finish commits on the node, and the sync asks the node to commit again before it copies: nothing is pending the
	// second time, so that commit is empty and not an error.
	assert.Equal(t, []string{syncNode + "|" + f.task.WorktreePath, syncNode + "|" + f.task.WorktreePath}, f.node.commits, "the WIP commit runs on the node, and the sync commits again")
	assert.Len(t, f.results.fetched, 1, "the master takes the branch copy")
	assert.Equal(t, []string{syncNode + "|" + f.task.WorktreePath + "|" + f.task.Branch + "|abc123"}, f.node.removals)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusAwaitingReview}, f.repo.statuses)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.marked, "the result is pending until the sync confirms it")
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared, "the sync confirmed the copy and the cleanup")
}

// A node that is offline when the task finishes does not lose the task: the finish still awaits review, the result
// stays pending, and the node keeps its worktree for the retry.
func TestFinishRemoteTaskWithUnreachableNodeAwaitsReviewAndStaysPending(t *testing.T) {
	f := newSyncFixture(models.StatusIdle)
	f.results.fetchErr = werrors.ErrNodeNotReady

	err := finishWithResultSync(f, &fakeRuntime{}).Execute(context.Background(), f.task.ID)

	require.NoError(t, err, "the finish succeeds: the work is committed on the node")
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusAwaitingReview}, f.repo.statuses)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.marked)
	assert.Empty(t, f.node.removals, "nothing is removed before the master has the copy")
	assert.Empty(t, f.state.cleared, "the task stays pending for the retry")
	assert.Contains(t, f.state.pending, f.task.ID)
}

// A failed commit on the node rolls the finish back and marks nothing pending: nothing was handed over.
func TestFinishRemoteTaskCommitFailureRollsBackWithoutPending(t *testing.T) {
	f := newSyncFixture(models.StatusInterrupted)
	commitErr := werrors.ErrNodeNotReady
	useCase := application.NewFinishTask(f.lifecycle, &failingCommitWorktree{fakeNodeWorktree: f.node, err: commitErr}, &fakeRuntime{}, application.NewAttachmentCleanup(&fakeAttachments{}, &fakeStorage{}))
	useCase.SetResultSync(f.useCase())

	err := useCase.Execute(context.Background(), f.task.ID)

	assert.ErrorIs(t, err, commitErr)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusInterrupted}, f.repo.statuses, "the task goes back to its status")
	assert.Empty(t, f.state.marked)
	assert.Empty(t, f.results.fetched)
}

// A local task finishes exactly as before: its commit runs on this PC without a node, and neither the node results nor
// the pending state are touched, even when a result sync is wired.
func TestFinishLocalTaskIsUnchangedWithAResultSyncWired(t *testing.T) {
	f := newSyncFixture(models.StatusIdle)
	f.task.NodeID = ""
	f.repo = newFakeRepository(f.task)
	lifecycle, _ := newLifecycle(f.repo)
	f.lifecycle = lifecycle
	f.state = newFakeResultState()
	runtime := &fakeRuntime{}

	require.NoError(t, finishWithResultSync(f, runtime).Execute(context.Background(), f.task.ID))

	assert.Equal(t, []string{"|" + f.task.WorktreePath}, f.node.commits, "the commit runs without a node")
	assert.Empty(t, f.results.fetched)
	assert.Empty(t, f.node.removals)
	assert.Empty(t, f.state.marked)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusAwaitingReview}, f.repo.statuses)
}

// failingCommitWorktree fails the commit, as an unreachable node does.
type failingCommitWorktree struct {
	*fakeNodeWorktree
	err error
}

func (w *failingCommitWorktree) CommitAll(context.Context, string, string) (bool, error) {
	return false, w.err
}
