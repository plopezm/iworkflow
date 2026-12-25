//nolint:wrapcheck // Domain validation errors are returned unwrapped: their text is user-visible, as in the other use cases.
package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	// btwStoppedError is the message of a fork stopped by the user, by the end of its task or by the shutdown.
	btwStoppedError = "the answer was stopped"
	// btwInterruptedError is the message of a question a restart left streaming. It is written at start-up.
	btwInterruptedError = "the answer was interrupted by a restart"
	// btwStoreTimeout bounds the write of the end of an answer. It is not tied to the fork, which may be cancelled.
	btwStoreTimeout = 10 * time.Second
	// btwFinishAttempts is how many times the end of an answer is written: a write that fails is retried, so a finished
	// answer is not lost to a transient store error.
	btwFinishAttempts = 3
	// btwFinishBackoff is the pause before the first retry of the end of an answer; each later pause doubles.
	btwFinishBackoff = 100 * time.Millisecond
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
// discarded, reset or removed task drops its thread too.
//
// The thread is the follow-up context of the composer and lives in memory. Every question is also stored when it is
// asked, and its answer or failure when it ends: the stored questions outlive the thread and the end of the task, and
// leave the store when the task starts over or is deleted (see Questions and forget).
type Btw struct {
	lifecycle *TaskLifecycle
	runtime   outbound.AgentRuntime
	btw       outbound.BtwRuntime
	questions outbound.BtwQuestionRepository
	// sessions gives the claude session the task's main agent reports, which the fork resumes. Optional: nil forks the
	// latest session of the folder, as before.
	agentSessions outbound.TaskAgentSessions
	clock         Clock
	newUUID       UUIDGenerator
	base          context.Context
	stop          context.CancelFunc
	runs          sync.WaitGroup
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
// port that forks the session, the store of the questions, the clock and the generator of question ids. It registers
// its discard on the lifecycle, so the thread ends with the task.
func NewBtw(lifecycle *TaskLifecycle, runtime outbound.AgentRuntime, btw outbound.BtwRuntime, questions outbound.BtwQuestionRepository, clock Clock, newUUID UUIDGenerator) *Btw {
	base, stop := context.WithCancel(context.Background())
	useCase := &Btw{
		lifecycle: lifecycle, runtime: runtime, btw: btw, questions: questions, clock: clock, newUUID: newUUID,
		base: base, stop: stop, sessions: map[string]*btwSession{}, callTimeout: defaultCallTimeout,
	}
	lifecycle.OnTaskEnded(useCase.Discard)
	lifecycle.OnSessionDropped(useCase.forget)
	return useCase
}

// btwLaunchChecker tells whether the launch recorded for a task has a btw adapter. The agent runtime router satisfies it:
// the use case asks it for a task that names no runtime, since that task's runtime is only the default it was launched with.
type btwLaunchChecker interface {
	BtwAvailable(id models.TaskID) bool
}

// supportsBtw tells whether the task can be asked a btw question. A task that names a runtime is answered by the capability
// of that runtime. A task that names none is answered by the launch it recorded, the same answer the page offers it.
func (u *Btw) supportsBtw(task models.Task) bool {
	if task.Agent.Runtime != nil {
		return u.runtime.RuntimeCapabilities(task.Agent.Runtime).Btw
	}
	checker, ok := u.runtime.(btwLaunchChecker)
	return ok && checker.BtwAvailable(task.ID)
}

// Ask sends a side question about the task and returns the thread with the new turn still streaming. The question is
// stored before its fork starts, so a question that cannot be stored is refused and nothing is forked. The answer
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
	// A task on an irelay node has its worktree there: a fork here would run on this PC, so it is refused before anything forks.
	if task.IsRemote() {
		return models.BtwThread{}, werrors.NodeBtwUnsupported()
	}
	// A backlog task has no session, and an ended task has no thread to continue.
	if endsTask(task.Status) || task.WorktreePath == "" {
		return models.BtwThread{}, werrors.ErrBtwNotRunnable
	}
	if !u.supportsBtw(task) {
		return models.BtwThread{}, werrors.ErrBtwUnsupported
	}

	key := id.String()
	if u.busy(key) {
		return models.BtwThread{}, werrors.ErrBtwBusy
	}
	sessionID, err := u.forkSession(ctx, id)
	if err != nil {
		return models.BtwThread{}, err
	}
	questionID, err := u.newUUID()
	if err != nil {
		return models.BtwThread{}, fmt.Errorf("new id of the btw question: %w", err)
	}
	stored := models.StoredBtwQuestion{
		ID:       questionID.String(),
		TaskID:   id,
		Question: question.String(),
		Status:   models.BtwTurnStreaming,
		AskedAt:  u.clock(),
	}
	if err := u.questions.Add(ctx, stored); err != nil {
		return models.BtwThread{}, fmt.Errorf("store the btw question: %w", err)
	}
	u.announce(ctx, id)

	u.mu.Lock()
	session, existing := u.sessions[key]
	if !existing {
		session = &btwSession{thread: models.BtwThread{ForkedAt: u.clock()}}
	}
	prompt := btwPrompt(session.thread.Turns, question.String())
	session.thread.Turns = append(session.thread.Turns, models.BtwTurn{ID: stored.ID, Question: question.String(), Status: models.BtwTurnStreaming})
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
		u.run(forkCtx, session, turn, id, task.WorktreePath, sessionID, models.BtwQuestionFromPrompt(prompt))
	}()
	return snapshot, nil
}

// SetAgentSessions makes the forks resume the session the task's main agent reports, instead of the latest one of the folder.
func (u *Btw) SetAgentSessions(sessions outbound.TaskAgentSessions) {
	u.agentSessions = sessions
}

// forkSession returns the session the task's main agent reported, which the fork resumes, or "" when none is stored: the
// fork then continues the latest session of the folder. A pending session (a new agent that has not reported yet) refuses
// the question, as does a store that cannot be read: a fork of another session would answer from the wrong context.
func (u *Btw) forkSession(ctx context.Context, id models.TaskID) (string, error) {
	if u.agentSessions == nil {
		return "", nil
	}
	sessionID, found, err := u.agentSessions.Find(ctx, id)
	if err != nil {
		return "", fmt.Errorf("load the session of the btw question: %w", err)
	}
	if !found {
		return "", nil
	}
	if sessionID == pendingSession {
		return "", werrors.ErrBtwNotRunnable
	}
	return sessionID, nil
}

// busy reports whether the thread of the task is still writing an answer.
func (u *Btw) busy(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	session, ok := u.sessions[key]
	return ok && session.thread.Streaming()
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

// Questions returns the stored questions of the task, newest first. They are kept when the task finishes or merges; a
// discard, a reset to backlog or a new session deletes them (see forget), and so does deleting the task.
func (u *Btw) Questions(ctx context.Context, id models.TaskID) ([]models.StoredBtwQuestion, error) {
	questions, err := u.questions.ListByTask(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list the btw questions: %w", err)
	}
	return questions, nil
}

// Question returns one stored question of the task. A question that does not exist, or that belongs to another
// task, is ErrBtwQuestionNotFound.
func (u *Btw) Question(ctx context.Context, id models.TaskID, questionID string) (models.StoredBtwQuestion, error) {
	found, err := u.questions.Find(ctx, questionID)
	if err != nil {
		return models.StoredBtwQuestion{}, fmt.Errorf("find the btw question: %w", err)
	}
	if found == nil || found.TaskID != id {
		return models.StoredBtwQuestion{}, werrors.ErrBtwQuestionNotFound
	}
	return *found, nil
}

// ReconcileInterrupted runs once at start-up, before any question is asked: no fork survives a restart, so every
// question still streaming in the store is failed. It returns how many there were.
func (u *Btw) ReconcileInterrupted(ctx context.Context) (int, error) {
	failed, err := u.questions.FailStreaming(ctx, btwInterruptedError, u.clock())
	if err != nil {
		return 0, fmt.Errorf("fail the interrupted btw questions: %w", err)
	}
	return failed, nil
}

// Discard cancels the fork of the task, waits for it to leave and removes the thread. Discarding a task without a
// thread does nothing. The end of the task comes here through the lifecycle. The stored questions stay.
func (u *Btw) Discard(id models.TaskID) {
	u.askMu.Lock()
	session := u.detach(id)
	u.askMu.Unlock()
	session.stop()
}

// forget ends the btw questions of a task that starts over (discarded, reset to backlog, or given a new session): the fork
// is stopped and has left before the stored questions are deleted, so its end is never written over the deletion. The
// open lists are told of the change either way. It is called only once the action succeeded.
func (u *Btw) forget(ctx context.Context, id models.TaskID) {
	u.askMu.Lock()
	session := u.detach(id)
	u.askMu.Unlock()
	session.stop()
	if err := u.questions.DeleteByTask(ctx, id); err != nil {
		slog.Warn("could not delete the btw questions of a task that started over", "task_id", id.String(), "error", err)
	}
	u.announce(ctx, id)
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
func (u *Btw) run(ctx context.Context, session *btwSession, turn int, id models.TaskID, cwd string, sessionID string, question models.BtwQuestion) {
	callCtx, cancel := context.WithTimeout(ctx, u.callTimeout)
	defer cancel()
	sink := func(event models.BtwEvent) {
		u.apply(ctx, id, session, turn, event)
	}
	err := u.btw.Ask(callCtx, id, cwd, sessionID, question, sink)
	if errors.Is(err, werrors.ErrBtwSessionGone) && sessionID != "" {
		// The stored session no longer exists and the fork streamed nothing, so the turn is still empty. The stored id is
		// cleared only while it is still the gone one, and the question is asked again with the session the store holds
		// then: none means the latest session of the folder, and a pending mark refuses the question.
		next, retryErr := u.lifecycle.sessionBook.afterGone(context.WithoutCancel(ctx), u.agentSessions, id, sessionID)
		if retryErr != nil {
			err = retryErr
		} else {
			slog.Warn("the stored btw session is gone; asking again with the session the task holds now", "task_id", id.String())
			err = u.btw.Ask(callCtx, id, cwd, next, question, sink)
		}
	}
	if err != nil {
		u.apply(ctx, id, session, turn, models.NewBtwFailed(failureOf(err)))
		return
	}
	u.apply(ctx, id, session, turn, models.NewBtwFailed(btwEmptyAnswer))
}

// announce tells the open lists of the task that its btw questions changed. The notice is live only: when it cannot be sent
// the lists catch up on their next refresh, so the failure is logged and nothing else follows from it.
func (u *Btw) announce(ctx context.Context, id models.TaskID) {
	if err := u.lifecycle.NotifyBtwQuestionsChanged(ctx, id); err != nil {
		slog.Warn("cannot announce the btw questions", "task_id", id.String(), "error", err)
	}
}

// apply folds one event into the turn. Events for a turn that already ended are ignored. The end of the turn is
// stored once it is in the thread; a write that keeps failing is only logged, and the question then stays streaming
// until the next start marks it failed.
func (u *Btw) apply(ctx context.Context, id models.TaskID, session *btwSession, turn int, event models.BtwEvent) {
	u.mu.Lock()
	current := &session.thread.Turns[turn]
	if current.Status != models.BtwTurnStreaming {
		u.mu.Unlock()
		return
	}
	switch event.Kind {
	case models.BtwDelta:
		current.Answer += event.Text
		u.mu.Unlock()
		return
	case models.BtwDone:
		session.thread.Tokens += event.Tokens
		if strings.TrimSpace(current.Answer) == "" {
			current.Status = models.BtwTurnFailed
			current.Error = btwEmptyAnswer
		} else {
			current.Status = models.BtwTurnDone
		}
	case models.BtwFailed:
		current.Status = models.BtwTurnFailed
		current.Error = failureMessage(event.Text)
	default:
		u.mu.Unlock()
		return
	}
	ended := *current
	u.mu.Unlock()
	u.save(ctx, id, ended)
}

// save stores the end of a turn. The fork may have been cancelled, and the end must still be stored, so the write keeps
// the values of ctx but not its cancellation, and has its own bound. A failed write is retried after a pause that doubles,
// up to btwFinishAttempts writes; the pauses stop when the bound ends. A stored end is announced to the open lists.
func (u *Btw) save(ctx context.Context, id models.TaskID, turn models.BtwTurn) {
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), btwStoreTimeout)
	defer cancel()
	backoff := btwFinishBackoff
	for attempt := 1; ; attempt++ {
		err := u.questions.Finish(storeCtx, turn.ID, turn.Status, turn.Answer, turn.Error, u.clock())
		if err == nil {
			u.announce(storeCtx, id)
			return
		}
		if attempt >= btwFinishAttempts {
			slog.Warn("cannot store the end of a btw answer", "question_id", turn.ID, "attempts", attempt, "error", err)
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-storeCtx.Done():
			timer.Stop()
			slog.Warn("cannot store the end of a btw answer", "question_id", turn.ID, "attempts", attempt, "error", err)
			return
		case <-timer.C:
		}
		backoff *= 2
	}
}

// failureOf turns the error of the port into the message a failed turn shows.
func failureOf(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return btwTimeoutError
	}
	if errors.Is(err, context.Canceled) {
		return btwStoppedError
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
