package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// btwStoredFixture is a btw use case over a store and a task, with a fork the test controls.
type btwStoredFixture struct {
	btw       *application.Btw
	store     *btwStoreFake
	port      *btwRuntimeFake
	lifecycle *application.TaskLifecycle
	task      models.Task
}

func newBtwStoredFixture(t *testing.T, task models.Task, store *btwStoreFake, ask btwAsk) btwStoredFixture {
	t.Helper()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	port := &btwRuntimeFake{ask: ask}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, store, clock, btwUUIDs)
	t.Cleanup(btw.Close)
	return btwStoredFixture{btw: btw, store: store, port: port, lifecycle: lifecycle, task: task}
}

// answerOK is a fork that answers with the given text and ends.
func answerOK(text string) btwAsk {
	return func(_ context.Context, sink func(models.BtwEvent)) error {
		sink(models.NewBtwDelta(text))
		sink(models.NewBtwDone(7))
		return nil
	}
}

// awaitStored waits until the stored question is no longer streaming and returns it. The store is written after the
// thread turns final, so a test that reads the store must wait for it.
func awaitStored(t *testing.T, store *btwStoreFake, id string) models.StoredBtwQuestion {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, row := range store.all() {
			if row.ID == id && row.Status != models.BtwTurnStreaming {
				return row
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the question %s was not stored as ended", id)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestBtwAskStoresTheQuestionThenItsAnswer(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fx := newBtwStoredFixture(t, task, store, answerOK("Hola mundo"))

	thread, err := fx.btw.Ask(context.Background(), task.ID, "  ¿Qué cambió?  ")
	require.NoError(t, err)
	require.Len(t, thread.Turns, 1)
	turnID := thread.Turns[0].ID
	require.NotEmpty(t, turnID, "every turn carries a stable id")

	stored := awaitStored(t, store, turnID)
	assert.Equal(t, task.ID, stored.TaskID)
	assert.Equal(t, "¿Qué cambió?", stored.Question)
	assert.Equal(t, models.BtwTurnDone, stored.Status)
	assert.Equal(t, "Hola mundo", stored.Answer)
	assert.Empty(t, stored.Error)
	require.NotNil(t, stored.EndedAt)
	assert.Equal(t, fixedNow, stored.AskedAt)
	assert.Len(t, store.all(), 1)
}

func TestBtwAskStoresTheQuestionAsStreamingWhileTheForkRuns(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	proceed := make(chan struct{})
	fx := newBtwStoredFixture(t, task, store, func(ctx context.Context, sink func(models.BtwEvent)) error {
		select {
		case <-proceed:
		case <-ctx.Done():
			return ctx.Err()
		}
		sink(models.NewBtwDone(0))
		return nil
	})

	thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Y ahora?")
	require.NoError(t, err)
	stored := store.all()
	require.Len(t, stored, 1, "the question is stored before the fork answers")
	assert.Equal(t, thread.Turns[0].ID, stored[0].ID)
	assert.Equal(t, models.BtwTurnStreaming, stored[0].Status)
	assert.Nil(t, stored[0].EndedAt)

	close(proceed)
	awaitStored(t, store, thread.Turns[0].ID)
}

// A failed or empty answer is stored as failed, with the message the thread shows.
func TestBtwStoresFailedAndEmptyAnswers(t *testing.T) {
	tests := []struct {
		name      string
		ask       btwAsk
		wantError string
	}{
		{
			name: "the fork fails",
			ask: func(context.Context, func(models.BtwEvent)) error {
				return errBtwStoreDown
			},
			wantError: errBtwStoreDown.Error(),
		},
		{
			name: "the fork ends with no answer text",
			ask: func(_ context.Context, sink func(models.BtwEvent)) error {
				sink(models.NewBtwDone(0))
				return nil
			},
			wantError: "empty answer",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := newTask(models.StatusIdle)
			store := newBtwStoreFake()
			fx := newBtwStoredFixture(t, task, store, tc.ask)

			thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
			require.NoError(t, err)
			stored := awaitStored(t, store, thread.Turns[0].ID)
			assert.Equal(t, models.BtwTurnFailed, stored.Status)
			assert.Equal(t, tc.wantError, stored.Error)
			assert.Empty(t, stored.Answer)
		})
	}
}

// Stopping an answer (the ✕ or the end of the task) keeps it listed as failed, and the rows stay.
func TestBtwDiscardKeepsTheStoppedQuestionListed(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fork := newBlockingFork()
	fx := newBtwStoredFixture(t, task, store, fork.ask)

	thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué falta?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)

	fx.btw.Discard(task.ID)

	_, live := fx.btw.Snapshot(task.ID)
	assert.False(t, live, "discard clears the composer thread")
	listed, err := fx.btw.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1, "discard never deletes the stored question")
	assert.Equal(t, thread.Turns[0].ID, listed[0].ID)
	assert.Equal(t, models.BtwTurnFailed, listed[0].Status)
	assert.Equal(t, "the answer was stopped", listed[0].Error)
	assert.NotNil(t, listed[0].EndedAt)
}

// Closing the use case (shutdown) stops the streaming answers and stores them as failed.
func TestBtwCloseStoresTheStreamingQuestionAsFailed(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fork := newBlockingFork()
	fx := newBtwStoredFixture(t, task, store, fork.ask)

	thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué falta?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)

	fx.btw.Close()

	stored := awaitStored(t, store, thread.Turns[0].ID)
	assert.Equal(t, models.BtwTurnFailed, stored.Status)
	assert.Equal(t, "the answer was stopped", stored.Error)
}

// The end of the task (merged here) clears the thread but keeps the stored questions.
func TestBtwTaskEndKeepsTheStoredQuestions(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fx := newBtwStoredFixture(t, task, store, answerOK("Listo"))

	thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué hiciste?")
	require.NoError(t, err)
	awaitStored(t, store, thread.Turns[0].ID)

	require.NoError(t, fx.lifecycle.Transition(context.Background(), task.ID, models.StatusMerged, nil))

	_, live := fx.btw.Snapshot(task.ID)
	assert.False(t, live)
	listed, err := fx.btw.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "Listo", listed[0].Answer)
	assert.Equal(t, models.BtwTurnDone, listed[0].Status)
}

// Questions come back newest first and one is found by its id; a question of another task is not found.
func TestBtwQuestionsListNewestFirstAndFindOne(t *testing.T) {
	task := newTask(models.StatusIdle)
	other := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fx := newBtwStoredFixture(t, task, store, answerOK("uno"))

	first, err := fx.btw.Ask(context.Background(), task.ID, "¿Primera?")
	require.NoError(t, err)
	awaitStored(t, store, first.Turns[0].ID)
	second, err := fx.btw.Ask(context.Background(), task.ID, "¿Segunda?")
	require.NoError(t, err)
	awaitStored(t, store, second.Turns[1].ID)

	listed, err := fx.btw.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, second.Turns[1].ID, listed[0].ID, "newest first")
	assert.Equal(t, first.Turns[0].ID, listed[1].ID)

	one, err := fx.btw.Question(context.Background(), task.ID, first.Turns[0].ID)
	require.NoError(t, err)
	assert.Equal(t, "¿Primera?", one.Question)

	_, err = fx.btw.Question(context.Background(), task.ID, "no-such-question")
	require.ErrorIs(t, err, werrors.ErrBtwQuestionNotFound)
	_, err = fx.btw.Question(context.Background(), other.ID, first.Turns[0].ID)
	require.ErrorIs(t, err, werrors.ErrBtwQuestionNotFound, "a question is only found under its own task")
}

// Questions the use case refuses are never stored.
func TestBtwRefusedQuestionsAreNotStored(t *testing.T) {
	idle := newTask(models.StatusIdle)
	backlog := newTask(models.StatusBacklog)
	tests := []struct {
		name     string
		task     models.Task
		capable  bool
		question string
		wantErr  error
	}{
		{name: "empty question", task: idle, capable: true, question: "  ", wantErr: werrors.ErrBtwQuestionEmpty},
		{name: "question too long", task: idle, capable: true, question: strings.Repeat("x", models.MaxBtwQuestionRunes+1), wantErr: werrors.ErrBtwQuestionTooLong},
		{name: "backlog task", task: backlog, capable: true, question: "¿Qué?", wantErr: werrors.ErrBtwNotRunnable},
		{name: "runtime without btw", task: idle, capable: false, question: "¿Qué?", wantErr: werrors.ErrBtwUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newBtwStoreFake()
			lifecycle, _ := newLifecycle(newFakeRepository(tc.task))
			port := &btwRuntimeFake{}
			btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: tc.capable}, port, store, clock, btwUUIDs)
			t.Cleanup(btw.Close)

			_, err := btw.Ask(context.Background(), tc.task.ID, tc.question)
			require.ErrorIs(t, err, tc.wantErr)
			assert.Empty(t, store.all())
		})
	}
}

// A question that cannot be stored is refused and its fork never starts.
func TestBtwAskFailsWhenTheQuestionCannotBeStored(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	store.addErr = errBtwStoreDown
	fx := newBtwStoredFixture(t, task, store, answerOK("nunca"))

	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.ErrorIs(t, err, errBtwStoreDown)
	assert.Empty(t, fx.port.asked(), "the fork does not start without a stored question")
}

// The questions survive the use case: a new one over the same store lists the ones of the old one.
func TestBtwQuestionsSurviveARestart(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fx := newBtwStoredFixture(t, task, store, answerOK("Persistida"))
	thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Quedará?")
	require.NoError(t, err)
	awaitStored(t, store, thread.Turns[0].ID)
	fx.btw.Close()

	restarted := application.NewBtw(fx.lifecycle, btwAgentRuntimeFake{btw: true}, &btwRuntimeFake{}, store, clock, btwUUIDs)
	t.Cleanup(restarted.Close)
	listed, err := restarted.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "Persistida", listed[0].Answer)
	assert.Equal(t, models.BtwTurnDone, listed[0].Status)
}

// At start-up, the questions a dead process left streaming are failed; ended ones are left alone.
func TestBtwReconcileInterruptedFailsTheStreamingQuestions(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fx := newBtwStoredFixture(t, task, store, answerOK("ok"))
	store.rows = []models.StoredBtwQuestion{
		{ID: "streaming", TaskID: task.ID, Question: "¿Corta?", Status: models.BtwTurnStreaming, AskedAt: fixedNow},
		{ID: "answered", TaskID: task.ID, Question: "¿Fin?", Answer: "sí", Status: models.BtwTurnDone, AskedAt: fixedNow},
	}

	interrupted, err := fx.btw.ReconcileInterrupted(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, interrupted)

	listed, err := fx.btw.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, models.BtwTurnDone, listed[0].Status, "the answered one keeps its answer")
	assert.Equal(t, "sí", listed[0].Answer)
	assert.Equal(t, models.BtwTurnFailed, listed[1].Status)
	assert.Equal(t, "the answer was interrupted by a restart", listed[1].Error)
}

// A failed write of the end of an answer is retried: the completed answer is stored once the write goes through.
func TestBtwRetriesAFailedFinishSoACompletedAnswerIsStored(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	store.finishFailures = 1
	fx := newBtwStoredFixture(t, task, store, answerOK("Completa"))

	thread, err := fx.btw.Ask(context.Background(), task.ID, "¿Se guarda?")
	require.NoError(t, err)
	stored := awaitStored(t, store, thread.Turns[0].ID)

	assert.Equal(t, models.BtwTurnDone, stored.Status)
	assert.Equal(t, "Completa", stored.Answer)
	assert.Equal(t, 2, store.finishCalls(), "one failed write and one retry")
}

// A question refused because the previous answer still streams is not stored, and its fork never starts.
func TestBtwBusyRefusalIsNotStored(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	fork := newBlockingFork()
	fx := newBtwStoredFixture(t, task, store, fork.ask)

	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Primera?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)

	_, err = fx.btw.Ask(context.Background(), task.ID, "¿Segunda?")

	require.ErrorIs(t, err, werrors.ErrBtwBusy)
	assert.Len(t, store.all(), 1, "the refused question leaves no row")
	assert.Len(t, fx.port.asked(), 1, "the refused question forks nothing")
	fx.btw.Discard(task.ID)
}

// When every write of the end of an answer fails, the writes stop after their attempts and the question stays
// streaming: the next start marks it failed (see ReconcileInterrupted).
func TestBtwGivesUpStoringTheEndAfterItsAttemptsAndLeavesTheQuestionStreaming(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	store.finishFailures = 100
	fx := newBtwStoredFixture(t, task, store, answerOK("Perdida"))

	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Y si falla?")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return store.finishCalls() == 3 }, 5*time.Second, time.Millisecond)
	time.Sleep(20 * time.Millisecond)

	assert.Equal(t, 3, store.finishCalls(), "the writes stop after the last attempt")
	listed, err := fx.btw.Questions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, models.BtwTurnStreaming, listed[0].Status)
}
