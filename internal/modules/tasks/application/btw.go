//nolint:wrapcheck // Domain validation errors are returned unwrapped: their text is user-visible, as in the other use cases.
package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// btwPromptHeader opens every prompt sent to the fork: it frames the question as a side conversation and keeps
	// the answer read-only.
	btwPromptHeader = "This is a side conversation about the task, outside its main conversation. Answer with the context of the task. The answer must stay read-only: do not edit files, run commands that change anything, or write to the repository."
	// btwHistoryTurns bounds how many earlier answered turns are sent with a follow-up.
	btwHistoryTurns = 6
	// btwHistoryAnswerRunes bounds each earlier answer sent with a follow-up.
	btwHistoryAnswerRunes = 2000
	// btwErrorRunes bounds the message kept for a failed turn.
	btwErrorRunes = 300
	// btwEmptyAnswer is the message of a turn that ended without any answer text.
	btwEmptyAnswer = "empty answer"
	// btwFallbackError is the message of a failure that carried no text.
	btwFallbackError = "the answer failed"
	// btwTimeoutError is the message of a fork cut by the call timeout.
	btwTimeoutError = "the answer took too long"
)

// btwSession is the thread of one task, held in memory only. cancel and done belong to the fork that runs (or ran)
// last: cancel stops it and done is closed when it leaves.
type btwSession struct {
	thread models.BtwThread
	cancel context.CancelFunc
	done   chan struct{}
}

// Btw answers side questions about a task by forking its session. The forks are owned by the use case: each one
// runs in its own goroutine, Discard stops the fork of a task and forgets its thread, and Close stops every fork and
// waits for them. A thread ends with its task: NewBtw registers Discard on the lifecycle, so a finished, merged,
// discarded, reset or removed task drops its thread too. Threads are never stored: they are lost when the process ends.
type Btw struct {
	lifecycle *TaskLifecycle
	runtime   outbound.AgentRuntime
	btw       outbound.BtwRuntime
	clock     Clock
	base      context.Context
	stop      context.CancelFunc
	runs      sync.WaitGroup
	// askMu orders a question against the end of its task. Ask reads the task and starts its fork under it, and Discard
	// detaches the thread under it, so a question that read the task before it ended is discarded with the rest, and one
	// that reads it after is refused. It is always taken before mu, and never held while a fork is waited for.
	askMu    sync.Mutex
	mu       sync.Mutex
	sessions map[string]*btwSession
	// callTimeout bounds one fork, so a hung child cannot keep a turn streaming forever.
	callTimeout time.Duration
}

// NewBtw builds the use case over the task lifecycle, the agent runtime that declares the capabilities, the btw
// port that forks the session and the clock. It registers its discard on the lifecycle, so the thread ends with the task.
func NewBtw(lifecycle *TaskLifecycle, runtime outbound.AgentRuntime, btw outbound.BtwRuntime, clock Clock) *Btw {
	base, stop := context.WithCancel(context.Background())
	useCase := &Btw{
		lifecycle: lifecycle, runtime: runtime, btw: btw, clock: clock,
		base: base, stop: stop, sessions: map[string]*btwSession{}, callTimeout: defaultCallTimeout,
	}
	lifecycle.OnTaskEnded(useCase.Discard)
	return useCase
}

// Ask sends a side question about the task and returns the thread with the new turn still streaming. The answer
// arrives in the background: read it with Snapshot. A question sent while the previous answer streams is rejected.
//
//nolint:contextcheck // The fork outlives the request that starts it: it is owned by the use case base context, not by ctx.
func (u *Btw) Ask(ctx context.Context, id models.TaskID, raw string) (models.BtwThread, error) {
	question, err := models.NewBtwQuestion(raw)
	if err != nil {
		return models.BtwThread{}, err
	}
	u.askMu.Lock()
	defer u.askMu.Unlock()
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.BtwThread{}, fmt.Errorf("load the task of the btw question: %w", err)
	}
	// A backlog task has no session, and an ended task has no thread to continue.
	if endsTask(task.Status) || task.WorktreePath == "" {
		return models.BtwThread{}, werrors.ErrBtwNotRunnable
	}
	if !u.runtime.RuntimeCapabilities(task.Agent.Runtime).Btw {
		return models.BtwThread{}, werrors.ErrBtwUnsupported
	}

	key := id.String()
	u.mu.Lock()
	session, existing := u.sessions[key]
	if !existing {
		session = &btwSession{thread: models.BtwThread{ForkedAt: u.clock()}}
	}
	if session.thread.Streaming() {
		u.mu.Unlock()
		return models.BtwThread{}, werrors.ErrBtwBusy
	}
	prompt := btwPrompt(session.thread.Turns, question.String())
	session.thread.Turns = append(session.thread.Turns, models.BtwTurn{Question: question.String(), Status: models.BtwTurnStreaming})
	turn := len(session.thread.Turns) - 1
	forkCtx, cancel := context.WithCancel(u.base)
	done := make(chan struct{})
	session.cancel = cancel
	session.done = done
	if !existing {
		u.sessions[key] = session
	}
	snapshot := copyBtwThread(session.thread)
	u.runs.Add(1)
	u.mu.Unlock()

	go func() {
		defer u.runs.Done()
		defer close(done)
		defer cancel()
		u.run(forkCtx, session, turn, id, task.WorktreePath, models.BtwQuestionFromPrompt(prompt))
	}()
	return snapshot, nil
}

// Snapshot returns a copy of the thread of the task, or false when it has none. Changing the copy changes nothing.
func (u *Btw) Snapshot(id models.TaskID) (models.BtwThread, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	session, ok := u.sessions[id.String()]
	if !ok {
		return models.BtwThread{}, false
	}
	return copyBtwThread(session.thread), true
}

// Discard cancels the fork of the task, waits for it to leave and removes the thread. Discarding a task without a
// thread does nothing. The user's ✕ and the end of the task both come here.
func (u *Btw) Discard(id models.TaskID) {
	u.askMu.Lock()
	session := u.detach(id)
	u.askMu.Unlock()
	session.stop()
}

// detach removes the thread of the task and returns its session, or nil when it has none.
func (u *Btw) detach(id models.TaskID) *btwSession {
	key := id.String()
	u.mu.Lock()
	defer u.mu.Unlock()
	session, ok := u.sessions[key]
	if !ok {
		return nil
	}
	delete(u.sessions, key)
	return session
}

// stop cancels the fork of the session, if any, and waits for it to leave.
func (s *btwSession) stop() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	<-s.done
}

// Close stops every fork and waits for them to leave.
func (u *Btw) Close() {
	u.stop()
	u.runs.Wait()
}

// run asks the fork and ends the turn exactly once: the port's terminal event wins; without one, an error fails the
// turn with its first line, and a clean return without any answer fails it as an empty answer.
func (u *Btw) run(ctx context.Context, session *btwSession, turn int, id models.TaskID, cwd string, question models.BtwQuestion) {
	callCtx, cancel := context.WithTimeout(ctx, u.callTimeout)
	defer cancel()
	err := u.btw.Ask(callCtx, id, cwd, question, func(event models.BtwEvent) {
		u.apply(session, turn, event)
	})
	if err != nil {
		u.apply(session, turn, models.NewBtwFailed(failureOf(err)))
		return
	}
	u.apply(session, turn, models.NewBtwFailed(btwEmptyAnswer))
}

// apply folds one event into the turn. Events for a turn that already ended are ignored.
func (u *Btw) apply(session *btwSession, turn int, event models.BtwEvent) {
	u.mu.Lock()
	defer u.mu.Unlock()
	current := &session.thread.Turns[turn]
	if current.Status != models.BtwTurnStreaming {
		return
	}
	switch event.Kind {
	case models.BtwDelta:
		current.Answer += event.Text
	case models.BtwDone:
		session.thread.Tokens += event.Tokens
		if strings.TrimSpace(current.Answer) == "" {
			current.Status = models.BtwTurnFailed
			current.Error = btwEmptyAnswer
			return
		}
		current.Status = models.BtwTurnDone
	case models.BtwFailed:
		current.Status = models.BtwTurnFailed
		current.Error = failureMessage(event.Text)
	}
}

// failureOf turns the error of the port into the message a failed turn shows.
func failureOf(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return btwTimeoutError
	}
	return failureMessage(err.Error())
}

// failureMessage keeps the first line of a failure, so a stack trace never reaches the thread.
func failureMessage(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return btwFallbackError
	}
	return btwCapRunes(line, btwErrorRunes)
}

// btwPrompt is the text the fork receives: the header, then the answered turns of the thread as earlier side
// questions (the last few, answers cut), then the question. Turns that failed are not history.
func btwPrompt(turns []models.BtwTurn, question string) string {
	var answered []models.BtwTurn
	for _, turn := range turns {
		if turn.Status == models.BtwTurnDone {
			answered = append(answered, turn)
		}
	}
	if len(answered) > btwHistoryTurns {
		answered = answered[len(answered)-btwHistoryTurns:]
	}

	var b strings.Builder
	b.WriteString(btwPromptHeader)
	b.WriteString("\n\n")
	if len(answered) == 0 {
		b.WriteString("Question:\n")
		b.WriteString(question)
		return b.String()
	}
	b.WriteString("Earlier side questions and their answers:\n\n")
	for _, turn := range answered {
		b.WriteString("Question: " + turn.Question + "\nAnswer: " + btwCapRunes(turn.Answer, btwHistoryAnswerRunes) + "\n\n")
	}
	b.WriteString("Current question:\n")
	b.WriteString(question)
	return b.String()
}

// btwCapRunes cuts text to limit runes and marks the cut with an ellipsis.
func btwCapRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

// copyBtwThread copies the turns, so a reader never shares the slice the fork writes.
func copyBtwThread(thread models.BtwThread) models.BtwThread {
	thread.Turns = append([]models.BtwTurn(nil), thread.Turns...)
	return thread
}
