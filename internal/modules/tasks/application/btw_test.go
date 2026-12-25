package application_test

import (
	"context"
	"errors"
	"strings"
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
	btw   *application.Btw
	port  *btwRuntimeFake
	store *btwStoreFake
	task  models.Task
}

// newBtwFixture wires the use case over a store, a task, a runtime that declares btw as capable (or not) and a fake fork.
// The use case is closed when the test ends.
func newBtwFixture(t *testing.T, task models.Task, capable bool, ask btwAsk) btwFixture {
	t.Helper()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	port := &btwRuntimeFake{ask: ask}
	store := newBtwStoreFake()
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: capable}, port, store, clock, btwUUIDs)
	t.Cleanup(btw.Close)
	return btwFixture{btw: btw, port: port, store: store, task: task}
}

// awaitIdle waits until no answer of the task is written any more.
func awaitIdle(t *testing.T, btw *application.Btw, id models.TaskID) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, live := btw.Live(id); !live {
			return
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

// historyPrompt builds the prompt the tests expect when the conversation has earlier answered turns.
func historyPrompt(pairs [][2]string, current string) string {
	var b strings.Builder
	b.WriteString(btwHeader + "\n\nEarlier side questions and their answers:\n\n")
	for _, pair := range pairs {
		b.WriteString("Question: " + pair[0] + "\nAnswer: " + pair[1] + "\n\n")
	}
	b.WriteString("Current question:\n" + current)
	return b.String()
}

// answerEach returns a fork that answers the i-th question with answers[i]; a turn listed in failed fails instead.
func answerEach(answers []string, failed map[int]bool) (btwAsk, *atomic.Int64) {
	var call atomic.Int64
	ask := func(_ context.Context, sink func(models.BtwEvent)) error {
		index := int(call.Add(1) - 1)
		if failed[index] {
			return errors.New("fallo")
		}
		sink(models.NewBtwDelta(answers[index]))
		sink(models.NewBtwDone(0))
		return nil
	}
	return ask, &call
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

	asked, err := fx.btw.Ask(context.Background(), task.ID, "  ¿Qué cambió?  ")
	require.NoError(t, err)
	assert.Equal(t, "¿Qué cambió?", asked.Question)
	assert.Equal(t, models.BtwTurnStreaming, asked.Status)
	assert.Equal(t, asked.ID, asked.ConversationID, "the first question names its conversation")

	live, ok := fx.btw.Live(task.ID)
	require.True(t, ok)
	assert.Equal(t, asked.ID, live.ID)
	assert.Empty(t, live.Answer)

	close(proceed)
	awaitIdle(t, fx.btw, task.ID)
	stored := fx.store.all()
	require.Len(t, stored, 1)
	assert.Equal(t, "Hola mundo", stored[0].Answer)
	assert.Equal(t, models.BtwTurnDone, stored[0].Status)
	assert.Empty(t, stored[0].Error)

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
			_, err := fx.btw.Ask(context.Background(), tc.task.ID, tc.question)
			require.ErrorIs(t, err, tc.wantErr)
			assert.Empty(t, fx.port.asked(), "the fork must not start")
			assert.Empty(t, fx.store.all(), "a refused question is not stored")
			_, live := fx.btw.Live(tc.task.ID)
			assert.False(t, live, "no answer must be written")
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

// One streaming answer per task: a question sent while one streams is refused and nothing of it is stored or forked.
// The next question, once the answer ended, is a follow-up of the same conversation.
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

	first, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)

	_, err = fx.btw.Ask(context.Background(), task.ID, "otra")
	require.ErrorIs(t, err, werrors.ErrBtwBusy)
	_, err = fx.btw.FollowUp(context.Background(), task.ID, first.ID, "otra")
	require.ErrorIs(t, err, werrors.ErrBtwBusy, "a follow-up waits for the answer too")
	assert.Len(t, fx.port.asked(), 1, "a rejected question must not reach the fork")
	assert.Len(t, fx.store.all(), 1, "a rejected question must not be stored")

	close(release)
	awaitIdle(t, fx.btw, task.ID)
	_, err = fx.btw.FollowUp(context.Background(), task.ID, first.ID, "¿Y ahora?")
	require.NoError(t, err, "a finished answer must allow the next question")
	awaitIdle(t, fx.btw, task.ID)
	conversation, err := fx.btw.Conversation(context.Background(), task.ID, first.ID)
	require.NoError(t, err)
	require.Len(t, conversation.Turns, 2)
	assert.Equal(t, "¿Y ahora?", conversation.Turns[1].Question)
	assert.Equal(t, models.BtwTurnDone, conversation.Turns[1].Status)
}

func TestBtwEachTurnEndsExactlyOnce(t *testing.T) {
	tests := []struct {
		name       string
		ask        btwAsk
		wantStatus models.BtwTurnStatus
		wantAnswer string
		wantError  string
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
			wantStatus: models.BtwTurnFailed, wantError: "empty answer",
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
			wantStatus: models.BtwTurnDone, wantAnswer: "hola",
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
			wantStatus: models.BtwTurnFailed, wantAnswer: "a", wantError: "x",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := newTask(models.StatusIdle)
			fx := newBtwFixture(t, task, true, tc.ask)
			_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
			require.NoError(t, err)

			awaitIdle(t, fx.btw, task.ID)
			stored := fx.store.all()
			require.Len(t, stored, 1)
			assert.Equal(t, tc.wantStatus, stored[0].Status)
			assert.Equal(t, tc.wantAnswer, stored[0].Answer)
			assert.Equal(t, tc.wantError, stored[0].Error)
		})
	}
}

// A follow-up carries the answered turns of its own conversation, read from the store, and nothing else.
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
			ask, _ := answerEach(tc.answers, tc.failed)
			fx := newBtwFixture(t, task, true, ask)

			root, err := fx.btw.Ask(context.Background(), task.ID, tc.questions[0])
			require.NoError(t, err)
			awaitIdle(t, fx.btw, task.ID)
			for _, question := range tc.questions[1:] {
				_, err := fx.btw.FollowUp(context.Background(), task.ID, root.ID, question)
				require.NoError(t, err)
				awaitIdle(t, fx.btw, task.ID)
			}

			calls := fx.port.asked()
			require.Len(t, calls, len(tc.questions))
			assert.Equal(t, tc.want(tc.questions, tc.answers), calls[len(calls)-1].prompt)
		})
	}
}

// A question asked as a new conversation has no earlier turns, even when another conversation of the task has answers.
func TestBtwNewConversationCarriesNoHistory(t *testing.T) {
	task := newTask(models.StatusIdle)
	ask, _ := answerEach([]string{"Se añadió el login.", "Otra ventana."}, nil)
	fx := newBtwFixture(t, task, true, ask)
	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué cambió?")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)

	other, err := fx.btw.Ask(context.Background(), task.ID, "¿Y en otra ventana?")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)

	calls := fx.port.asked()
	require.Len(t, calls, 2)
	assert.Equal(t, btwHeader+"\n\nQuestion:\n¿Y en otra ventana?", calls[1].prompt)
	assert.Equal(t, other.ID, other.ConversationID, "a new conversation is named by its own first question")
}

// The history of a follow-up is read from the store, so a conversation answered by an earlier process still carries its
// context after a restart.
func TestBtwFollowUpAfterARestartCarriesTheStoredHistory(t *testing.T) {
	task := newTask(models.StatusIdle)
	store := newBtwStoreFake()
	before := newBtwStoredFixture(t, task, store, answerOK("Se añadió el login."))
	root, err := before.btw.Ask(context.Background(), task.ID, "¿Qué cambió?")
	require.NoError(t, err)
	awaitIdle(t, before.btw, task.ID)
	before.btw.Close()

	after := newBtwStoredFixture(t, task, store, answerOK("Sí, con tests."))
	_, err = after.btw.FollowUp(context.Background(), task.ID, root.ID, "¿Y los tests?")
	require.NoError(t, err)
	awaitIdle(t, after.btw, task.ID)

	calls := after.port.asked()
	require.Len(t, calls, 1)
	assert.Equal(t, historyPrompt([][2]string{{"¿Qué cambió?", "Se añadió el login."}}, "¿Y los tests?"), calls[0].prompt)
}

// A follow-up names a conversation of its own task. Another task's conversation, or one that does not exist, is not found and
// forks nothing.
func TestBtwFollowUpOfAnotherTasksConversationIsNotFound(t *testing.T) {
	task := newTask(models.StatusIdle)
	other := newTask(models.StatusIdle)
	lifecycle, _ := newLifecycle(newFakeRepository(task, other))
	port := &btwRuntimeFake{ask: answerOK("hola")}
	store := newBtwStoreFake()
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, store, clock, btwUUIDs)
	t.Cleanup(btw.Close)
	fx := btwFixture{btw: btw, port: port, store: store, task: task}
	root, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)

	_, err = fx.btw.FollowUp(context.Background(), other.ID, root.ID, "¿Y?")
	assert.ErrorIs(t, err, werrors.ErrBtwQuestionNotFound)
	_, err = fx.btw.FollowUp(context.Background(), task.ID, "no-such-conversation", "¿Y?")
	assert.ErrorIs(t, err, werrors.ErrBtwQuestionNotFound)
	_, err = fx.btw.FollowUp(context.Background(), task.ID, "", "¿Y?")
	assert.ErrorIs(t, err, werrors.ErrBtwQuestionNotFound)
	assert.Len(t, fx.port.asked(), 1, "a refused follow-up forks nothing")
	assert.Len(t, store.all(), 1, "a refused follow-up stores nothing")
}

// Each conversation is one entry of the list, newest first, and its turns come oldest first.
func TestBtwConversationsGroupTheTurnsOfEachWindow(t *testing.T) {
	task := newTask(models.StatusIdle)
	ask, _ := answerEach([]string{"a1", "a2", "a3"}, nil)
	fx := newBtwFixture(t, task, true, ask)
	first, err := fx.btw.Ask(context.Background(), task.ID, "q1")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)
	second, err := fx.btw.Ask(context.Background(), task.ID, "q2")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)
	followUp, err := fx.btw.FollowUp(context.Background(), task.ID, first.ID, "q3")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, task.ID)

	conversations, err := fx.btw.Conversations(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, conversations, 2)
	assert.Equal(t, first.ID, conversations[0].ID, "the conversation with the newest turn comes first")
	require.Len(t, conversations[0].Turns, 2)
	assert.Equal(t, first.ID, conversations[0].Turns[0].ID, "the first question comes first")
	assert.Equal(t, followUp.ID, conversations[0].Turns[1].ID)
	assert.Equal(t, second.ID, conversations[1].ID)
	assert.Len(t, conversations[1].Turns, 1)
}

// Live is a copy of the answer being written: changing it changes nothing.
func TestBtwLiveIsACopy(t *testing.T) {
	task := newTask(models.StatusIdle)
	proceed := make(chan struct{})
	fx := newBtwFixture(t, task, true, func(ctx context.Context, sink func(models.BtwEvent)) error {
		sink(models.NewBtwDelta("uno"))
		select {
		case <-proceed:
		case <-ctx.Done():
			return ctx.Err()
		}
		sink(models.NewBtwDone(3))
		return nil
	})
	_, err := fx.btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitAsks(t, fx.port, 1)
	require.Eventually(t, func() bool {
		live, ok := fx.btw.Live(task.ID)
		return ok && live.Answer == "uno"
	}, 5*time.Second, time.Millisecond)

	first, ok := fx.btw.Live(task.ID)
	require.True(t, ok)
	first.Answer = "mutado"
	first.Question = "mutado"

	second, ok := fx.btw.Live(task.ID)
	require.True(t, ok)
	assert.Equal(t, "uno", second.Answer)
	assert.Equal(t, "¿Qué?", second.Question)
	close(proceed)
}

func TestBtwDiscardCancelsTheBlockedForkAndLeavesNothing(t *testing.T) {
	task := newTask(models.StatusIdle)
	var sawCancel atomic.Bool
	returned := make(chan struct{})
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
	_, ok := fx.btw.Live(task.ID)
	assert.False(t, ok, "the answer in progress must be gone")

	fx.btw.Discard(task.ID)
	_, ok = fx.btw.Live(task.ID)
	assert.False(t, ok, "a second discard changes nothing")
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

	awaitIdle(t, fx.btw, task.ID)
	stored := fx.store.all()
	require.Len(t, stored, 1)
	assert.Equal(t, models.BtwTurnDone, stored[0].Status)
	assert.Equal(t, "sigue", stored[0].Answer)
}

// lastTurnStatus returns the status of the newest stored turn of the task, or fails the test when there is none.
func lastTurnStatus(t *testing.T, btw *application.Btw, id models.TaskID) models.BtwTurnStatus {
	t.Helper()
	conversations, err := btw.Conversations(context.Background(), id)
	require.NoError(t, err)
	require.NotEmpty(t, conversations, "the task has no btw question")
	turns := conversations[0].Turns
	return turns[len(turns)-1].Status
}
