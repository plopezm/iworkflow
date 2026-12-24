package application_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// btwHeader is the English header every fork prompt starts with.
const btwHeader = "This is a side conversation about the task, outside its main conversation. Answer with the context of the task. The answer must stay read-only: do not edit files, run commands that change anything, or write to the repository."

// btwAsk is the body of a fake fork: it may block on ctx and emits through the sink.
type btwAsk func(ctx context.Context, sink func(models.BtwEvent)) error

type btwFixture struct {
	btw  *application.Btw
	port *btwRuntimeFake
	task models.Task
}

// newBtwFixture wires the use case over a repository holding task, a runtime that declares btw as capable and a
// fake fork. The use case is closed when the test ends.
func newBtwFixture(t *testing.T, task models.Task, capable bool, ask btwAsk) btwFixture {
	t.Helper()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	port := &btwRuntimeFake{ask: ask}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: capable}, port, newBtwStoreFake(), clock, btwUUIDs)
	t.Cleanup(btw.Close)
	return btwFixture{btw: btw, port: port, task: task}
}

// awaitIdle waits until the last turn of the thread is no longer streaming and returns the thread.
func awaitIdle(t *testing.T, btw *application.Btw, id models.TaskID) models.BtwThread {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, ok := btw.Snapshot(id)
		if ok && !current.Streaming() {
			return current
		}
		if time.Now().After(deadline) {
			t.Fatal("the btw answer did not end")
		}
		time.Sleep(time.Millisecond)
	}
}

// awaitAsks waits until the fork has received n questions. The fork starts in the background, so a test must wait
// for it before it counts the questions.
func awaitAsks(t *testing.T, port *btwRuntimeFake, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(port.asked()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("the fork received %d questions, want %d", len(port.asked()), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// historyPrompt builds the prompt the tests expect when the thread has earlier pairs.
func historyPrompt(pairs [][2]string, current string) string {
	var b strings.Builder
	b.WriteString(btwHeader + "\n\nEarlier side questions and their answers:\n\n")
	for _, pair := range pairs {
		b.WriteString("Question: " + pair[0] + "\nAnswer: " + pair[1] + "\n\n")
	}
	b.WriteString("Current question:\n" + current)
	return b.String()
}

func TestBtwAskStreamsDeltasThenDone(t *testing.T) {
	task := newTask(models.StatusIdle)
	proceed := make(chan struct{})
	fx := newBtwFixture(t, task, true, func(ctx context.Context, sink func(models.BtwEvent)) error {
		select {
		case <-proceed:
		case <-ctx.Done():
			return ctx.Err()
		}
		sink(models.NewBtwDelta("Hola"))
		sink(models.NewBtwDelta(" mundo"))
		sink(models.NewBtwDone(120))
		return nil
	})

	thread, err := fx.btw.Ask(context.Background(), task.ID, "  ¿Qué cambió?  ")
	require.NoError(t, err)
	assert.Equal(t, fixedNow, thread.ForkedAt)
	require.Len(t, thread.Turns, 1)
	assert.Equal(t, "¿Qué cambió?", thread.Turns[0].Question)
	assert.Equal(t, models.BtwTurnStreaming, thread.Turns[0].Status)
	assert.Empty(t, thread.Turns[0].Answer)
	assert.True(t, thread.Streaming())

	close(proceed)
	finished := awaitIdle(t, fx.btw, task.ID)
	require.Len(t, finished.Turns, 1)
	assert.Equal(t, "Hola mundo", finished.Turns[0].Answer)
	assert.Equal(t, models.BtwTurnDone, finished.Turns[0].Status)
	assert.Empty(t, finished.Turns[0].Error)
	assert.Equal(t, 120, finished.Tokens)
	assert.Equal(t, fixedNow, finished.ForkedAt)

	calls := fx.port.asked()
	require.Len(t, calls, 1)
	assert.Equal(t, task.ID, calls[0].taskID)
	assert.Equal(t, task.WorktreePath, calls[0].cwd)
	assert.Equal(t, btwHeader+"\n\nQuestion:\n¿Qué cambió?", calls[0].prompt)
}

func TestBtwAskRejectsBeforeForking(t *testing.T) {
	idle := newTask(models.StatusIdle)
	backlog := newTask(models.StatusBacklog)
	tests := []struct {
		name     string
		task     models.Task
		capable  bool
		question string
		wantErr  error
	}{
		{name: "empty question", task: idle, capable: true, question: "  \n ", wantErr: werrors.ErrBtwQuestionEmpty},
		{name: "question too long", task: idle, capable: true, question: strings.Repeat("x", models.MaxBtwQuestionRunes+1), wantErr: werrors.ErrBtwQuestionTooLong},
		{name: "backlog task", task: backlog, capable: true, question: "¿Qué?", wantErr: werrors.ErrBtwNotRunnable},
		{name: "task without worktree", task: withoutWorktree(idle), capable: true, question: "¿Qué?", wantErr: werrors.ErrBtwNotRunnable},
		{name: "runtime without btw", task: idle, capable: false, question: "¿Qué?", wantErr: werrors.ErrBtwUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newBtwFixture(t, tc.task, tc.capable, nil)
			thread, err := fx.btw.Ask(context.Background(), tc.task.ID, tc.question)
			require.ErrorIs(t, err, tc.wantErr)
			assert.Empty(t, thread.Turns)
			assert.Empty(t, fx.port.asked(), "the fork must not start")
			_, ok := fx.btw.Snapshot(tc.task.ID)
			assert.False(t, ok, "no thread must be created")
		})
	}
}

func TestBtwAskUnknownTaskIsNotFound(t *testing.T) {
	fx := newBtwFixture(t, newTask(models.StatusIdle), true, nil)
	missing, err := models.NewTaskID()
	require.NoError(t, err)

	_, err = fx.btw.Ask(context.Background(), missing, "¿Qué?")
	assert.ErrorIs(t, err, werrors.NotFound(""))
	assert.Empty(t, fx.port.asked())
}

func withoutWorktree(task models.Task) models.Task {
	task.WorktreePath = ""
	return task
}

func TestBtwAskIsBusyWhileTheAnswerStreams(t *testing.T) {
	task := newTask(models.StatusRunning)
	release := make(chan struct{})
	fx := newBtwFixture(t, task, true, func(ctx context.Context, sink func(models.BtwEvent)) error {
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		sink(models.NewBtwDelta("ok"))
		sink(models.NewBtwDone(0))
		return nil
	})

	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)

	_, err = fx.btw.Ask(context.Background(), task.ID, "otra")
	require.ErrorIs(t, err, werrors.ErrBtwBusy)
	assert.Len(t, fx.port.asked(), 1, "a rejected question must not reach the fork")
	during, ok := fx.btw.Snapshot(task.ID)
	require.True(t, ok)
	assert.Len(t, during.Turns, 1, "a rejected question must not be appended")

	close(release)
	first := awaitIdle(t, fx.btw, task.ID)
	assert.Equal(t, "ok", first.Turns[0].Answer)

	_, err = fx.btw.Ask(context.Background(), task.ID, "¿Y ahora?")
	require.NoError(t, err, "a finished answer must allow the next question")
	second := awaitIdle(t, fx.btw, task.ID)
	require.Len(t, second.Turns, 2)
	assert.Equal(t, "¿Y ahora?", second.Turns[1].Question)
	assert.Equal(t, models.BtwTurnDone, second.Turns[1].Status)
}

func TestBtwEachTurnEndsExactlyOnce(t *testing.T) {
	tests := []struct {
		name       string
		ask        btwAsk
		wantStatus models.BtwTurnStatus
		wantAnswer string
		wantError  string
		wantTokens int
	}{
		{
			name:       "error without events fails with its message",
			ask:        func(context.Context, func(models.BtwEvent)) error { return errors.New("el agente no arrancó") },
			wantStatus: models.BtwTurnFailed, wantError: "el agente no arrancó",
		},
		{
			name: "failed event fails with its message",
			ask: func(_ context.Context, sink func(models.BtwEvent)) error {
				sink(models.NewBtwFailed("boom"))
				return nil
			},
			wantStatus: models.BtwTurnFailed, wantError: "boom",
		},
		{
			name:       "no terminal event and no error fails as an empty answer",
			ask:        func(context.Context, func(models.BtwEvent)) error { return nil },
			wantStatus: models.BtwTurnFailed, wantError: "empty answer",
		},
		{
			name: "deltas then an error keep the partial answer",
			ask: func(_ context.Context, sink func(models.BtwEvent)) error {
				sink(models.NewBtwDelta("parcial"))
				return errors.New("cortado")
			},
			wantStatus: models.BtwTurnFailed, wantAnswer: "parcial", wantError: "cortado",
		},
		{
			name: "done with an empty answer fails",
			ask: func(_ context.Context, sink func(models.BtwEvent)) error {
				sink(models.NewBtwDone(10))
				return nil
			},
			wantStatus: models.BtwTurnFailed, wantError: "empty answer", wantTokens: 10,
		},
		{
			name: "an error keeps only its first line",
			ask: func(context.Context, func(models.BtwEvent)) error {
				return errors.New("boom\n\ngoroutine 1 [running]:\nmain.go:10")
			},
			wantStatus: models.BtwTurnFailed, wantError: "boom",
		},
		{
			name: "done is final: a later error does not change it",
			ask: func(_ context.Context, sink func(models.BtwEvent)) error {
				sink(models.NewBtwDelta("hola"))
				sink(models.NewBtwDone(5))
				return errors.New("tarde")
			},
			wantStatus: models.BtwTurnDone, wantAnswer: "hola", wantTokens: 5,
		},
		{
			name: "events after the terminal one are ignored",
			ask: func(_ context.Context, sink func(models.BtwEvent)) error {
				sink(models.NewBtwDelta("a"))
				sink(models.NewBtwFailed("x"))
				sink(models.NewBtwDelta("b"))
				sink(models.NewBtwDone(9))
				return nil
			},
			wantStatus: models.BtwTurnFailed, wantAnswer: "a", wantError: "x", wantTokens: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := newTask(models.StatusIdle)
			fx := newBtwFixture(t, task, true, tc.ask)
			_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
			require.NoError(t, err)

			thread := awaitIdle(t, fx.btw, task.ID)
			require.Len(t, thread.Turns, 1)
			turn := thread.Turns[0]
			assert.Equal(t, tc.wantStatus, turn.Status)
			assert.Equal(t, tc.wantAnswer, turn.Answer)
			assert.Equal(t, tc.wantError, turn.Error)
			assert.Equal(t, tc.wantTokens, thread.Tokens)
		})
	}
}

func TestBtwFollowUpPromptCarriesTheHistory(t *testing.T) {
	long := strings.Repeat("é", 2500)
	capped := strings.Repeat("é", 2000) + "…"
	tests := []struct {
		name      string
		questions []string
		answers   []string
		failed    map[int]bool
		want      func(questions []string, answers []string) string
	}{
		{
			name:      "the follow-up carries the earlier question and answer",
			questions: []string{"¿Qué cambió?", "¿Y los tests?"},
			answers:   []string{"Se añadió el login.", "Sí, con tests."},
			want: func(q, a []string) string {
				return historyPrompt([][2]string{{q[0], a[0]}}, q[1])
			},
		},
		{
			name:      "answers longer than the cap are cut",
			questions: []string{"¿Qué cambió?", "¿Y ahora?"},
			answers:   []string{long, "ok"},
			want: func(q, a []string) string {
				return historyPrompt([][2]string{{q[0], capped}}, q[1])
			},
		},
		{
			name:      "only the last six answered turns are sent",
			questions: []string{"q1", "q2", "q3", "q4", "q5", "q6", "q7", "q8"},
			answers:   []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"},
			want: func(q, a []string) string {
				var pairs [][2]string
				for i := 1; i < 7; i++ {
					pairs = append(pairs, [2]string{q[i], a[i]})
				}
				return historyPrompt(pairs, q[7])
			},
		},
		{
			name:      "failed turns are not sent as history",
			questions: []string{"q1", "q2", "q3"},
			answers:   []string{"a1", "", "a3"},
			failed:    map[int]bool{1: true},
			want: func(q, a []string) string {
				return historyPrompt([][2]string{{q[0], a[0]}}, q[2])
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := newTask(models.StatusIdle)
			var call atomic.Int64
			fx := newBtwFixture(t, task, true, func(_ context.Context, sink func(models.BtwEvent)) error {
				index := int(call.Add(1) - 1)
				if tc.failed[index] {
					return errors.New("fallo")
				}
				sink(models.NewBtwDelta(tc.answers[index]))
				sink(models.NewBtwDone(0))
				return nil
			})
			for _, question := range tc.questions {
				_, err := fx.btw.Ask(context.Background(), task.ID, question)
				require.NoError(t, err)
				awaitIdle(t, fx.btw, task.ID)
			}

			calls := fx.port.asked()
			require.Len(t, calls, len(tc.questions))
			assert.Equal(t, tc.want(tc.questions, tc.answers), calls[len(calls)-1].prompt)
		})
	}
}

func TestBtwDiscardCancelsTheBlockedForkAndLeavesNothing(t *testing.T) {
	task := newTask(models.StatusIdle)
	returned := make(chan struct{})
	var sawCancel atomic.Bool
	fx := newBtwFixture(t, task, true, func(ctx context.Context, _ func(models.BtwEvent)) error {
		defer close(returned)
		<-ctx.Done()
		sawCancel.Store(true)
		return ctx.Err()
	})
	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué falta?")
	require.NoError(t, err)

	fx.btw.Discard(task.ID)

	select {
	case <-returned:
	default:
		t.Fatal("Discard returned before the fork left")
	}
	assert.True(t, sawCancel.Load(), "the fork must see its context cancelled")
	_, ok := fx.btw.Snapshot(task.ID)
	assert.False(t, ok, "the thread must be gone")

	fx.btw.Discard(task.ID)
	_, ok = fx.btw.Snapshot(task.ID)
	assert.False(t, ok, "a second discard changes nothing")
}

// TestBtwWritesNothingToStorage proves the thread is in memory only: a full question, its answer and the discard
// leave no row, no task event and no status change behind.
func TestBtwWritesNothingToStorage(t *testing.T) {
	task := newTask(models.StatusIdle)
	repo := newFakeRepository(task)
	lifecycle, publisher := newLifecycle(repo)
	port := &btwRuntimeFake{ask: func(_ context.Context, sink func(models.BtwEvent)) error {
		sink(models.NewBtwDelta("respuesta"))
		sink(models.NewBtwDone(7))
		return nil
	}}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, newBtwStoreFake(), clock, btwUUIDs)
	t.Cleanup(btw.Close)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitIdle(t, btw, task.ID)
	btw.Discard(task.ID)

	assert.Empty(t, repo.events, "no task event may be appended")
	assert.Empty(t, repo.statuses, "the status must not change")
	assert.Zero(t, repo.insertCalls, "no task may be inserted")
	for _, event := range publisher.published {
		assert.IsType(t, models.BtwQuestionsChangedEventKind{}, event.Kind, "the only notice the thread sends to the task stream is the btw one")
	}
}

func TestBtwCloseCancelsAndWaitsForTheForks(t *testing.T) {
	task := newTask(models.StatusIdle)
	returned := make(chan struct{})
	fx := newBtwFixture(t, task, true, func(ctx context.Context, _ func(models.BtwEvent)) error {
		defer close(returned)
		<-ctx.Done()
		return ctx.Err()
	})
	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)

	fx.btw.Close()

	select {
	case <-returned:
	default:
		t.Fatal("Close returned before the fork left")
	}
}

func TestBtwForkOutlivesTheRequestThatStartedIt(t *testing.T) {
	task := newTask(models.StatusIdle)
	proceed := make(chan struct{})
	fx := newBtwFixture(t, task, true, func(ctx context.Context, sink func(models.BtwEvent)) error {
		select {
		case <-proceed:
		case <-ctx.Done():
			return ctx.Err()
		}
		sink(models.NewBtwDelta("sigue"))
		sink(models.NewBtwDone(0))
		return nil
	})
	request, cancel := context.WithCancel(context.Background())
	_, err := fx.btw.Ask(request, task.ID, "¿Qué?")
	require.NoError(t, err)

	cancel()
	close(proceed)

	thread := awaitIdle(t, fx.btw, task.ID)
	assert.Equal(t, models.BtwTurnDone, thread.Turns[0].Status)
	assert.Equal(t, "sigue", thread.Turns[0].Answer)
}

func TestBtwSnapshotIsACopy(t *testing.T) {
	task := newTask(models.StatusIdle)
	fx := newBtwFixture(t, task, true, func(_ context.Context, sink func(models.BtwEvent)) error {
		sink(models.NewBtwDelta("uno"))
		sink(models.NewBtwDone(3))
		return nil
	})
	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)

	first, ok := fx.btw.Snapshot(task.ID)
	require.True(t, ok)
	first.Turns[0].Answer = "mutado"
	first.Turns[0].Question = "mutado"
	first.Turns = append(first.Turns, models.BtwTurn{Question: "fantasma"})
	first.Tokens = 999

	second, ok := fx.btw.Snapshot(task.ID)
	require.True(t, ok)
	require.Len(t, second.Turns, 1)
	assert.Equal(t, "uno", second.Turns[0].Answer)
	assert.Equal(t, "¿Qué?", second.Turns[0].Question)
	assert.Equal(t, 3, second.Tokens)
}

func TestBtwSnapshotWhileStreamingIsSafe(t *testing.T) {
	task := newTask(models.StatusIdle)
	proceed := make(chan struct{})
	fx := newBtwFixture(t, task, true, func(_ context.Context, sink func(models.BtwEvent)) error {
		<-proceed
		for range 200 {
			sink(models.NewBtwDelta("x"))
		}
		sink(models.NewBtwDone(1))
		return nil
	})
	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)

	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for range 200 {
				copied, ok := fx.btw.Snapshot(task.ID)
				if ok {
					copied.Turns[0].Answer += "y"
					copied.Turns = copied.Turns[:0]
				}
			}
		}()
	}
	close(proceed)
	readers.Wait()

	thread := awaitIdle(t, fx.btw, task.ID)
	assert.Equal(t, strings.Repeat("x", 200), thread.Turns[0].Answer, "mutating snapshots must not reach the job")
}
