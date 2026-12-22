package application_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// blockingFork is a fork that stays in its answer until its context is cancelled. left is closed when it returns,
// and cancelled records that it returned because it was cancelled.
type blockingFork struct {
	left      chan struct{}
	cancelled atomic.Bool
}

func newBlockingFork() *blockingFork {
	return &blockingFork{left: make(chan struct{})}
}

func (f *blockingFork) ask(ctx context.Context, _ func(models.BtwEvent)) error {
	defer close(f.left)
	<-ctx.Done()
	f.cancelled.Store(true)
	return ctx.Err()
}

// endFixture is a task with a btw thread in flight: the fork blocks until it is cancelled. The lifecycle is the one
// the btw use case is registered on, so the use cases that end the task reach the thread.
type endFixture struct {
	task      models.Task
	lifecycle *application.TaskLifecycle
	repo      *fakeRepository
	btw       *application.Btw
	port      *btwRuntimeFake
	fork      *blockingFork
	worktrees *fakeWorktree
	runtime   *fakeRuntime
}

func newEndFixture(t *testing.T, task models.Task) *endFixture {
	t.Helper()
	repo := newFakeRepository(task)
	lifecycle, _ := newLifecycle(repo)
	fork := newBlockingFork()
	port := &btwRuntimeFake{ask: fork.ask}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, newBtwStoreFake(), clock, btwUUIDs)
	t.Cleanup(btw.Close)
	return &endFixture{
		task:      task,
		lifecycle: lifecycle,
		repo:      repo,
		btw:       btw,
		port:      port,
		fork:      fork,
		worktrees: &fakeWorktree{mergeOutcome: models.MergedOutcome()},
		runtime:   &fakeRuntime{},
	}
}

// ask starts a question about the task and waits until its fork is running.
func (fx *endFixture) ask(t *testing.T) {
	t.Helper()
	_, err := fx.btw.Ask(context.Background(), fx.task.ID, "¿Qué falta?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)
}

// assertThreadGone checks that the fork was cancelled and has left (the end path waited for it), and that the
// thread is no longer there.
func (fx *endFixture) assertThreadGone(t *testing.T) {
	t.Helper()
	select {
	case <-fx.fork.left:
	default:
		t.Fatal("the fork must be cancelled and have left before the task end returns")
	}
	assert.True(t, fx.fork.cancelled.Load(), "the fork must see its context cancelled")
	_, ok := fx.btw.Snapshot(fx.task.ID)
	assert.False(t, ok, "the thread must be gone once the task ended")
}

// assertThreadAlive checks that the task keeps its thread and its fork keeps running.
func (fx *endFixture) assertThreadAlive(t *testing.T) {
	t.Helper()
	select {
	case <-fx.fork.left:
		t.Fatal("the fork must keep running while the task keeps running")
	default:
	}
	_, ok := fx.btw.Snapshot(fx.task.ID)
	assert.True(t, ok, "the thread must stay while the task keeps running")
}

// setRow changes the stored status of the task, for the end paths that delete rows in a given state.
func (fx *endFixture) setRow(status models.TaskStatus) {
	row := fx.repo.tasks[fx.task.ID]
	row.Status = status
	fx.repo.tasks[fx.task.ID] = row
}

// TestBtwThreadEndsWithItsTask runs every path that ends a task while its btw fork is blocked mid-answer. Each path
// must cancel the fork, wait for it and drop the thread. The status the question is asked in is one the path can
// reach: a merge needs a conflict, a reset or a delete needs a backlog row that a reset leaves behind.
func TestBtwThreadEndsWithItsTask(t *testing.T) {
	cases := []struct {
		name   string
		status models.TaskStatus
		// arrange changes the stored row before the path runs, for the paths that delete a row in a given state.
		arrange func(fx *endFixture)
		end     func(t *testing.T, fx *endFixture)
	}{
		{
			name:   "finish leaves the task awaiting review",
			status: models.StatusIdle,
			end: func(t *testing.T, fx *endFixture) {
				finish := application.NewFinishTask(fx.lifecycle, fx.worktrees, fx.runtime, application.NewAttachmentCleanup(&fakeAttachments{}, &fakeStorage{}))
				require.NoError(t, finish.Execute(context.Background(), fx.task.ID))
			},
		},
		{
			name:   "merge integrates the task",
			status: models.StatusConflict,
			end: func(t *testing.T, fx *endFixture) {
				_, err := application.NewMergeTask(fx.lifecycle, fx.worktrees, nil, nil).Execute(context.Background(), fx.task.ID)
				require.NoError(t, err)
			},
		},
		{
			name:   "discard removes the task",
			status: models.StatusIdle,
			end: func(t *testing.T, fx *endFixture) {
				require.NoError(t, application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))
			},
		},
		{
			name:   "reset sends the task back to backlog",
			status: models.StatusIdle,
			end: func(t *testing.T, fx *endFixture) {
				require.NoError(t, application.NewResetTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))
			},
		},
		{
			name:   "delete removes a backlog task",
			status: models.StatusIdle,
			// A reset leaves a backlog row, and the thread must not outlive it: the row is put in that state directly.
			arrange: func(fx *endFixture) { fx.setRow(models.StatusBacklog) },
			end: func(t *testing.T, fx *endFixture) {
				require.NoError(t, application.NewDeleteTask(fx.lifecycle, &fakeStorage{}).Execute(context.Background(), fx.task.ID))
			},
		},
		{
			name:   "prune deletes a merged task older than the retention",
			status: models.StatusIdle,
			arrange: func(fx *endFixture) {
				fx.setRow(models.StatusMerged)
				row := fx.repo.tasks[fx.task.ID]
				row.UpdatedAt = fixedNow.Add(-30 * 24 * time.Hour)
				fx.repo.tasks[fx.task.ID] = row
			},
			end: func(t *testing.T, fx *endFixture) {
				pruned, err := application.NewPruneMergedTasks(fx.lifecycle, &fakeStorage{}, &fakePrunePreference{}).Execute(context.Background(), fixedNow)
				require.NoError(t, err)
				require.Equal(t, 1, pruned)
			},
		},
		{
			name:    "workspace deletion removes its inactive tasks",
			status:  models.StatusIdle,
			arrange: func(fx *endFixture) { fx.setRow(models.StatusDiscarded) },
			end: func(t *testing.T, fx *endFixture) {
				require.NoError(t, application.NewDeleteWorkspaceTasks(fx.lifecycle, &fakeRemover{}, &fakeStorage{}).DeleteAll(context.Background(), "ws-1"))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newEndFixture(t, newTask(tc.status))
			fx.ask(t)
			if tc.arrange != nil {
				tc.arrange(fx)
			}

			tc.end(t, fx)

			fx.assertThreadGone(t)
		})
	}
}

// TestBtwThreadStaysWhileTheTaskKeepsRunning proves the thread is dropped only by an end: every status a live task
// moves through keeps its thread and its fork.
func TestBtwThreadStaysWhileTheTaskKeepsRunning(t *testing.T) {
	statuses := []models.TaskStatus{
		models.StatusRunning,
		models.StatusIdle,
		models.StatusInterrupted,
		models.StatusFailed,
		models.StatusConflict,
		models.StatusRateLimited,
	}
	for _, status := range statuses {
		t.Run(string(status), func(t *testing.T) {
			fx := newEndFixture(t, newTask(models.StatusIdle))
			fx.ask(t)

			require.NoError(t, fx.lifecycle.Transition(context.Background(), fx.task.ID, status, nil))

			fx.assertThreadAlive(t)
		})
	}
}

// TestBtwRefusesAQuestionAboutAnEndedTask: a task that ended has no thread to start, so a question is refused and
// no fork starts for it.
func TestBtwRefusesAQuestionAboutAnEndedTask(t *testing.T) {
	statuses := []models.TaskStatus{models.StatusAwaitingReview, models.StatusMerged, models.StatusDiscarded, models.StatusBacklog}
	for _, status := range statuses {
		t.Run(string(status), func(t *testing.T) {
			fx := newEndFixture(t, newTask(status))

			_, err := fx.btw.Ask(context.Background(), fx.task.ID, "¿Qué falta?")

			assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
			assert.Empty(t, fx.port.asked())
		})
	}
}

// gatedRepository holds the next lookup of a task right after it read the task, and reports when the status of a task is
// written. Every other call is the fake's.
type gatedRepository struct {
	*fakeRepository
	holdNextFind bool
	reading      chan struct{}
	release      chan struct{}
	written      chan struct{}
}

func (r *gatedRepository) Find(ctx context.Context, id models.TaskID) (*models.Task, error) {
	task, err := r.fakeRepository.Find(ctx, id)
	if r.holdNextFind {
		r.holdNextFind = false
		r.reading <- struct{}{}
		<-r.release
	}
	return task, err
}

func (r *gatedRepository) UpdateStatus(ctx context.Context, id models.TaskID, status models.TaskStatus, errorText *string) error {
	if err := r.fakeRepository.UpdateStatus(ctx, id, status, errorText); err != nil {
		return err
	}
	close(r.written)
	return nil
}

// TestBtwQuestionThatReadTheTaskBeforeItEndedIsDiscardedWithIt holds a question right after it read its task, while the
// task is still running, and ends the task in that window: the store has the ended status, the question still holds the
// stale read. The end waits for the question to start its fork (askMu), so the fork is cancelled and the thread is gone.
// A question asked once the task ended is refused, and starts no fork.
func TestBtwQuestionThatReadTheTaskBeforeItEndedIsDiscardedWithIt(t *testing.T) {
	task := newTask(models.StatusIdle)
	repo := &gatedRepository{
		fakeRepository: newFakeRepository(task),
		holdNextFind:   true,
		reading:        make(chan struct{}),
		release:        make(chan struct{}),
		written:        make(chan struct{}),
	}
	lifecycle, _ := newLifecycle(repo)
	fork := newBlockingFork()
	port := &btwRuntimeFake{ask: fork.ask}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, newBtwStoreFake(), clock, btwUUIDs)
	t.Cleanup(btw.Close)
	ctx := context.Background()

	askDone := make(chan error, 1)
	go func() {
		_, err := btw.Ask(ctx, task.ID, "¿Qué falta?")
		askDone <- err
	}()
	<-repo.reading

	endDone := make(chan error, 1)
	go func() {
		endDone <- lifecycle.Transition(ctx, task.ID, models.StatusMerged, nil)
	}()
	<-repo.written
	close(repo.release)

	require.NoError(t, <-askDone, "the question read an eligible task, so it starts its fork")
	require.NoError(t, <-endDone)
	select {
	case <-fork.left:
	default:
		t.Fatal("the end must wait for the fork it discards to leave")
	}
	assert.True(t, fork.cancelled.Load(), "the fork must see its context cancelled")
	_, ok := btw.Snapshot(task.ID)
	assert.False(t, ok, "the thread must be gone once the task ended")

	_, err := btw.Ask(ctx, task.ID, "otra pregunta")
	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Len(t, port.asked(), 1, "a question after the end must start no fork")
}

// TestDiscardTaskStillTellsTheJiraListenerWhenAThreadEnds: the discard listener is still told once the task is
// discarded, and the thread of the task is dropped before it, with no other effect on the listener.
func TestDiscardTaskStillTellsTheJiraListenerWhenAThreadEnds(t *testing.T) {
	fx := newEndFixture(t, newTask(models.StatusIdle))
	fx.ask(t)
	listener := &fakeDiscardListener{}
	useCase := application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime)
	useCase.SetDiscardListener(listener)

	require.NoError(t, useCase.Execute(context.Background(), fx.task.ID))

	assert.Equal(t, []models.TaskID{fx.task.ID}, listener.discarded)
	fx.assertThreadGone(t)
}

// TestDiscardTaskStillTellsTheJiraListenerWithoutAThread keeps the listener's behaviour when the task has no thread.
func TestDiscardTaskStillTellsTheJiraListenerWithoutAThread(t *testing.T) {
	fx := newEndFixture(t, newTask(models.StatusIdle))
	listener := &fakeDiscardListener{}
	useCase := application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime)
	useCase.SetDiscardListener(listener)

	require.NoError(t, useCase.Execute(context.Background(), fx.task.ID))

	assert.Equal(t, []models.TaskID{fx.task.ID}, listener.discarded)
}
