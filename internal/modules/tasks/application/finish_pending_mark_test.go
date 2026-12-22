package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A finish whose review transition fails after the pending mark was written must clear the mark: the task does not
// await review, so nothing may keep its result pending.
func TestFinishRemoteTaskReviewTransitionFailureClearsThePendingMark(t *testing.T) {
	f := newSyncFixture(models.StatusIdle)
	transitionErr := werrors.ErrNodeNotReady
	f.repo.updateStatusErrs = map[models.TaskStatus]error{models.StatusAwaitingReview: transitionErr}

	err := finishWithResultSync(f, &fakeRuntime{}).Execute(context.Background(), f.task.ID)

	require.ErrorIs(t, err, transitionErr)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.marked, "the mark was written before the transition")
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared, "a failed review transition clears the mark")
	assert.Empty(t, f.node.removals, "the node keeps its worktree")
	assert.Empty(t, f.results.fetched, "nothing was handed over")
}

// A mark write whose reply fails may still have landed (the commit reports the error after the write), so the finish
// clears the mark even though the write reported a failure, and the task is rolled back out of review.
func TestFinishRemoteTaskFailedMarkWriteClearsTheMarkThatMayHaveLanded(t *testing.T) {
	f := newSyncFixture(models.StatusIdle)
	markErr := werrors.ErrNodeNotReady
	f.state.markErr = markErr

	err := finishWithResultSync(f, &fakeRuntime{}).Execute(context.Background(), f.task.ID)

	require.ErrorIs(t, err, markErr)
	assert.Equal(t, []models.TaskID{f.task.ID}, f.state.cleared, "the mark that may have landed is cleared")
	assert.NotEqual(t, models.StatusAwaitingReview, f.repo.tasks[f.task.ID].Status, "the failed finish does not leave the task in review")
	assert.Empty(t, f.node.removals, "the node keeps its worktree")
	assert.Empty(t, f.results.fetched, "nothing was handed over")
}
