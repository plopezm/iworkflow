package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// errHostUnreachable is what an irelay node that cannot be reached answers to Exists.
var errHostUnreachable = werrors.ErrNodeNotReady

// A host that cannot tell whether the worktree exists is not a missing worktree: the use cases fail with that error
// and change nothing.
func TestResumeTaskFailsWhenTheHostCannotTellIfTheWorktreeExists(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	fx := newResumeFixture(task)
	fx.worktrees.existsErr = errHostUnreachable

	err := fx.resumeTask().Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errHostUnreachable)
	require.False(t, errors.Is(err, werrors.WorktreeMissing(task.WorktreePath)))
	assert.Empty(t, fx.runtime.started)
	assert.Empty(t, fx.repo.statuses)
	assert.Equal(t, task, fx.repo.tasks[task.ID])
}

func TestNewSessionFailsWhenTheHostCannotTellIfTheWorktreeExists(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	fx := newResumeFixture(task)
	fx.runtime.running[task.ID] = true
	fx.worktrees.existsErr = errHostUnreachable

	err := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errHostUnreachable)
	assert.Empty(t, fx.runtime.calls, "the live agent is not stopped when the host cannot be asked")
}

func TestGetTaskDiffFailsWhenTheHostCannotTellIfTheWorktreeExists(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	worktrees := &fakeWorktree{existsErr: errHostUnreachable}
	lifecycle, _ := newLifecycle(newFakeRepository(task))

	_, err := application.NewGetTaskDiff(lifecycle, worktrees).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errHostUnreachable)
	assert.Empty(t, worktrees.diffCalls, "the branch diff is no fallback for a host that cannot be asked")
	assert.Empty(t, worktrees.liveCalls)
}

func TestGetTaskCommittedDiffFailsWhenTheHostCannotTellIfTheWorktreeExists(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	worktrees := &fakeWorktree{existsErr: errHostUnreachable}
	lifecycle, _ := newLifecycle(newFakeRepository(task))

	_, err := application.NewGetTaskCommittedDiff(lifecycle, worktrees).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errHostUnreachable)
	assert.Empty(t, worktrees.diffCalls)
	assert.Empty(t, worktrees.committedCalls)
}

// Reconcile must not tell the user the worktree is gone when the host just could not be asked.
func TestReconcileTasksKeepsTheRestartMessageWhenTheHostCannotTellIfTheWorktreeExists(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	repo := newFakeRepository(task)
	lifecycle, _ := newLifecycle(repo)
	worktrees := &fakeWorktree{existsErr: errHostUnreachable}

	count, err := application.NewReconcileTasks(lifecycle, worktrees).Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, count)
	require.NotNil(t, repo.errorTexts[0])
	assert.Equal(t, reconcileRestartMessage, *repo.errorTexts[0])
}
