package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// forgetFixture is a task with two btw questions stored: one answered, and one whose fork streams until the task starts
// over. The lifecycle is the one the btw use case is registered on, so the use cases that start the task over reach it.
type forgetFixture struct {
	task      models.Task
	lifecycle *application.TaskLifecycle
	publisher *fakePublisher
	worktrees *fakeWorktree
	runtime   *fakeRuntime
	store     *btwStoreFake
	btw       *application.Btw
	port      *btwRuntimeFake
	fork      *blockingFork
}

func newForgetFixture(t *testing.T, task models.Task) *forgetFixture {
	t.Helper()
	lifecycle, publisher := newLifecycle(newFakeRepository(task))
	store := newBtwStoreFake()
	store.rows = append(store.rows, models.StoredBtwQuestion{
		ID: "answered", TaskID: task.ID, Question: "¿Antes?", Answer: "sí", Status: models.BtwTurnDone, AskedAt: fixedNow,
	})
	fork := newBlockingFork()
	port := &btwRuntimeFake{ask: fork.ask}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, store, clock, btwUUIDs)
	t.Cleanup(btw.Close)
	return &forgetFixture{
		task:      task,
		lifecycle: lifecycle,
		publisher: publisher,
		worktrees: &fakeWorktree{mergeOutcome: models.MergedOutcome()},
		runtime:   &fakeRuntime{},
		store:     store,
		btw:       btw,
		port:      port,
		fork:      fork,
	}
}

// ask starts the question whose fork streams until the task ends, and waits until the fork runs.
func (fx *forgetFixture) ask(t *testing.T) {
	t.Helper()
	_, err := fx.btw.Ask(context.Background(), fx.task.ID, "¿Y ahora?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)
}

// btwNotices counts the btw notices published so far.
func (fx *forgetFixture) btwNotices() int {
	count := 0
	for _, event := range fx.publisher.published {
		if _, ok := event.Kind.(models.BtwQuestionsChangedEventKind); ok {
			count++
		}
	}
	return count
}

// assertForgotten checks that the stored questions are gone, the thread is cleared, the fork was stopped before the
// deletion, and the open lists were told of the change after it.
func (fx *forgetFixture) assertForgotten(t *testing.T, noticesBefore int) {
	t.Helper()
	listed, err := fx.btw.Questions(context.Background(), fx.task.ID)
	require.NoError(t, err)
	assert.Empty(t, listed, "the stored questions of the task are deleted")
	_, live := fx.btw.Snapshot(fx.task.ID)
	assert.False(t, live, "the composer thread of the task is cleared")
	select {
	case <-fx.fork.left:
	default:
		t.Fatal("the streaming fork must be stopped and have left")
	}
	assert.Greater(t, fx.btwNotices(), noticesBefore, "the open lists are told the questions changed")
}

// assertKept checks that nothing was deleted: both questions are listed and the thread still exists.
func (fx *forgetFixture) assertKept(t *testing.T) {
	t.Helper()
	listed, err := fx.btw.Questions(context.Background(), fx.task.ID)
	require.NoError(t, err)
	assert.Len(t, listed, 2, "a failed action keeps the stored questions")
	_, live := fx.btw.Snapshot(fx.task.ID)
	assert.True(t, live, "a failed action keeps the thread")
}

// «Descartar» deletes the stored questions of the task once the discard succeeded.
func TestDiscardTaskDeletesTheBtwQuestionsAfterItSucceeds(t *testing.T) {
	fx := newForgetFixture(t, newTask(models.StatusIdle))
	fx.ask(t)
	noticesBefore := fx.btwNotices()

	require.NoError(t, application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))

	fx.assertForgotten(t, noticesBefore)
}

// A discard that fails keeps the questions: the task is still there.
func TestDiscardTaskKeepsTheBtwQuestionsWhenItFails(t *testing.T) {
	fx := newForgetFixture(t, newTask(models.StatusIdle))
	fx.ask(t)
	fx.worktrees.removeErr = errors.New("the worktree is locked")

	require.Error(t, application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))

	fx.assertKept(t)
}

// «Restablecer» deletes the stored questions of the task once the reset succeeded.
func TestResetTaskDeletesTheBtwQuestionsAfterItSucceeds(t *testing.T) {
	fx := newForgetFixture(t, newTask(models.StatusIdle))
	fx.ask(t)
	noticesBefore := fx.btwNotices()

	require.NoError(t, application.NewResetTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))

	fx.assertForgotten(t, noticesBefore)
}

// A reset that fails keeps the questions: the agent did not stop, so the task keeps its session.
func TestResetTaskKeepsTheBtwQuestionsWhenItFails(t *testing.T) {
	fx := newForgetFixture(t, newTask(models.StatusIdle))
	fx.ask(t)
	fx.runtime.stopErr = errors.New("the agent does not stop")

	require.Error(t, application.NewResetTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))

	fx.assertKept(t)
}

// «Sesión nueva» deletes the stored questions and clears the thread once the new session started.
func TestNewSessionDeletesTheBtwQuestionsAfterItSucceeds(t *testing.T) {
	task := newTask(models.StatusIdle)
	resume := newResumeFixture(task)
	resume.runtime.running[task.ID] = true
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-old"
	fx := newForgetFixture(t, task)
	fx.btw = application.NewBtw(resume.lifecycle, btwAgentRuntimeFake{btw: true}, fx.port, fx.store, clock, btwUUIDs)
	fx.btw.SetAgentSessions(sessions)
	t.Cleanup(fx.btw.Close)
	fx.lifecycle, fx.publisher = resume.lifecycle, resume.publisher
	fx.ask(t)
	noticesBefore := fx.btwNotices()
	newSession := resume.newSession(flushRecorder{runtime: resume.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.NoError(t, newSession.Execute(context.Background(), task.ID))

	fx.assertForgotten(t, noticesBefore)
}

// A «Sesión nueva» that fails before the old agent stops keeps the questions and the old agent.
func TestNewSessionKeepsTheBtwQuestionsWhenItFails(t *testing.T) {
	task := newTask(models.StatusIdle)
	resume := newResumeFixture(task)
	resume.runtime.running[task.ID] = true
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-old"
	fx := newForgetFixture(t, task)
	fx.btw = application.NewBtw(resume.lifecycle, btwAgentRuntimeFake{btw: true}, fx.port, fx.store, clock, btwUUIDs)
	fx.btw.SetAgentSessions(sessions)
	t.Cleanup(fx.btw.Close)
	fx.lifecycle, fx.publisher = resume.lifecycle, resume.publisher
	fx.ask(t)
	sessions.setErr = errors.New("database is locked")
	newSession := resume.newSession(flushRecorder{runtime: resume.runtime}, application.NewRestartGuard())
	newSession.SetAgentSessions(sessions)

	require.Error(t, newSession.Execute(context.Background(), task.ID))

	assert.NotContains(t, resume.runtime.calls, "stop", "the old agent keeps running")
	fx.assertKept(t)
}

// A question whose answer is still being written when the task starts over is stopped, and its end, including a retry
// of a failed write, is written before the questions are deleted: nothing is written back after the deletion.
func TestBtwQuestionEndedDuringTheDeletionIsNotWrittenBack(t *testing.T) {
	fx := newForgetFixture(t, newTask(models.StatusIdle))
	fx.store.finishFailures = 1
	fx.ask(t)

	require.NoError(t, application.NewDiscardTask(fx.lifecycle, fx.worktrees, fx.runtime).Execute(context.Background(), fx.task.ID))

	assert.Equal(t, 2, fx.store.finishCalls(), "the end of the stopped answer is retried before the deletion")
	assert.Empty(t, fx.store.all(), "the stopped answer is not written back over the deleted rows")
}
