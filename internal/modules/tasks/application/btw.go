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
	// btwHistoryTurns bounds how many earlier answered turns of the conversation are sent with a follow-up.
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

// btwSession is the btw state of one task, held in memory only: the answer being written, and the fork that writes it.
// live is that answer, nil when none is written; it grows as the fork streams and is stored when it ends. cancel and done
// belong to the fork that runs (or ran) last: cancel stops it and done is closed when it leaves.
type btwSession struct {
	live *models.StoredBtwQuestion
	// unsaved holds, by id, the ended turns the store refused: they stay part of their conversation's history.
	unsaved map[string]models.StoredBtwQuestion
	cancel  context.CancelFunc
	done    chan struct{}
}

// Btw answers side questions about a task by forking its session. The forks are owned by the use case: each one
// runs in its own goroutine, Discard stops the fork of a task and forgets the answer it writes, and Close stops every fork
// and waits for them. A task's btw session ends with the task: NewBtw registers Discard on the lifecycle, so a finished,
// merged, discarded, reset or removed task drops it too.
//
// A question is a turn of a conversation, and every turn is stored when it is asked and its answer or failure when it
// ends. The conversation is the follow-up context: a follow-up is sent with the answered turns of its conversation, read
// from the store, so it survives a restart. The stored turns leave the store when the task starts over or is deleted (see
// Conversations and forget).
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
	// detaches the session under it, so a question that read the task before it ended is discarded with the rest, and one
	// that reads it after is refused. It is always taken before mu, and never held while a fork is waited for.
	askMu    sync.Mutex
	mu       sync.Mutex
	sessions map[string]*btwSession
	// callTimeout bounds one fork, so a hung child cannot keep a turn streaming forever.
	callTimeout time.Duration
}

// NewBtw builds the use case over the task lifecycle, the agent runtime that declares the capabilities, the btw
// port that forks the session, the store of the questions, the clock and the generator of question ids. It registers
// its discard on the lifecycle, so the session ends with the task.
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

// Ask starts a new conversation with the question: it has no earlier turns, so the fork gets only this question. It returns
// the stored first turn, still streaming; the answer arrives in the background and is read with Live or Conversation.
// A question sent while an answer streams is rejected.
func (u *Btw) Ask(ctx context.Context, id models.TaskID, raw string) (models.StoredBtwQuestion, error) {
	return u.ask(ctx, id, "", raw)
}

// FollowUp asks a question in the conversation of the task that its first question names. The fork receives the answered
// turns of the conversation, read from the store, and nothing of the other conversations. A conversation the task does not
// have is ErrBtwQuestionNotFound.
func (u *Btw) FollowUp(ctx context.Context, id models.TaskID, conversationID string, raw string) (models.StoredBtwQuestion, error) {
	if conversationID == "" {
		return models.StoredBtwQuestion{}, werrors.ErrBtwQuestionNotFound
	}
	return u.ask(ctx, id, conversationID, raw)
}

// ask stores the question as a turn of conversationID, or of a new conversation when it is empty, and starts its fork. The
// question is stored before its fork starts, so a question that cannot be stored is refused and nothing is forked.
//
//nolint:contextcheck // The fork outlives the request that starts it: it is owned by the use case base context, not by ctx.
func (u *Btw) ask(ctx context.Context, id models.TaskID, conversationID string, raw string) (models.StoredBtwQuestion, error) {
	question, err := models.NewBtwQuestion(raw)
	if err != nil {
		return models.StoredBtwQuestion{}, err
	}
	u.askMu.Lock()
	defer u.askMu.Unlock()
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.StoredBtwQuestion{}, fmt.Errorf("load the task of the btw question: %w", err)
	}
	// A task on an irelay node has its worktree there: a fork here would run on this PC, so it is refused before anything forks.
	if task.IsRemote() {
		return models.StoredBtwQuestion{}, werrors.NodeBtwUnsupported()
	}
	// A backlog task has no session, and an ended task has no conversation to continue.
	if endsTask(task.Status) || task.WorktreePath == "" {
		return models.StoredBtwQuestion{}, werrors.ErrBtwNotRunnable
	}
	if !u.supportsBtw(task) {
		return models.StoredBtwQuestion{}, werrors.ErrBtwUnsupported
	}
	if u.busy(id.String()) {
		return models.StoredBtwQuestion{}, werrors.ErrBtwBusy
	}
	// The history is read before the new turn is stored, so the turn never answers itself.
	var history []models.StoredBtwQuestion
	if conversationID != "" {
		turns, err := u.questions.ListByConversation(ctx, id, conversationID)
		if err != nil {
			return models.StoredBtwQuestion{}, fmt.Errorf("load the btw conversation: %w", err)
		}
		if len(turns) == 0 {
			return models.StoredBtwQuestion{}, werrors.ErrBtwQuestionNotFound
		}
		history = turns
	}
	sessionID, err := u.forkSession(ctx, id)
	if err != nil {
		return models.StoredBtwQuestion{}, err
	}
	questionID, err := u.newUUID()
	if err != nil {
		return models.StoredBtwQuestion{}, fmt.Errorf("new id of the btw question: %w", err)
	}
	turnConversation := conversationID
	if turnConversation == "" {
		turnConversation = questionID.String()
	}
	stored := models.StoredBtwQuestion{
		ID:             questionID.String(),
		ConversationID: turnConversation,
		TaskID:         id,
		Question:       question.String(),
		Status:         models.BtwTurnStreaming,
		AskedAt:        u.clock(),
	}
	if err := u.questions.Add(ctx, stored); err != nil {
		return models.StoredBtwQuestion{}, fmt.Errorf("store the btw question: %w", err)
	}
	u.announce(ctx, id)

	key := id.String()
	u.mu.Lock()
	session, existing := u.sessions[key]
	if !existing {
		session = &btwSession{}
		u.sessions[key] = session
	}
	for i, turn := range history {
		if ended, ok := session.unsaved[turn.ID]; ok {
			history[i] = ended
		}
	}
	prompt := btwPrompt(history, question.String())
	live := stored
	session.live = &live
	forkCtx, cancel := context.WithCancel(u.base)
	done := make(chan struct{})
	session.cancel = cancel
	session.done = done
	u.runs.Add(1)
	u.mu.Unlock()

	go func() {
		defer u.runs.Done()
		defer close(done)
		defer cancel()
		u.run(forkCtx, session, &live, id, task.WorktreePath, sessionID, models.BtwQuestionFromPrompt(prompt))
	}()
	return stored, nil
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

// busy reports whether an answer of the task is still being written.
func (u *Btw) busy(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	session, ok := u.sessions[key]
	return ok && session.live != nil
}

// Live returns a copy of the answer the task is writing, or false when none is. Changing the copy changes nothing.
func (u *Btw) Live(id models.TaskID) (models.StoredBtwQuestion, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	session, ok := u.sessions[id.String()]
	if !ok || session.live == nil {
		return models.StoredBtwQuestion{}, false
	}
	return *session.live, true
}

// Conversations returns the stored conversations of the task, the one with the newest turn first; each one holds its
// turns oldest first. They are kept when the task finishes or merges; a discard, a reset to backlog or a new session deletes
// them (see forget), and so does deleting the task.
func (u *Btw) Conversations(ctx context.Context, id models.TaskID) ([]models.BtwConversation, error) {
	rows, err := u.questions.ListByTask(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list the btw questions: %w", err)
	}
	var conversations []models.BtwConversation
	index := map[string]int{}
	for _, row := range rows { // newest first
		at, ok := index[row.ConversationID]
		if !ok {
			at = len(conversations)
			index[row.ConversationID] = at
			conversations = append(conversations, models.BtwConversation{ID: row.ConversationID, TaskID: id})
		}
		conversations[at].Turns = append(conversations[at].Turns, row)
	}
	for i := range conversations {
		turns := conversations[i].Turns
		for left, right := 0, len(turns)-1; left < right; left, right = left+1, right-1 {
			turns[left], turns[right] = turns[right], turns[left]
		}
	}
	return conversations, nil
}

// Conversation returns one conversation of the task, its turns oldest first. A conversation the task does not have, or
// that belongs to another task, is ErrBtwQuestionNotFound.
func (u *Btw) Conversation(ctx context.Context, id models.TaskID, conversationID string) (models.BtwConversation, error) {
	turns, err := u.questions.ListByConversation(ctx, id, conversationID)
	if err != nil {
		return models.BtwConversation{}, fmt.Errorf("load the btw conversation: %w", err)
	}
	if len(turns) == 0 {
		return models.BtwConversation{}, werrors.ErrBtwQuestionNotFound
	}
	return models.BtwConversation{ID: conversationID, TaskID: id, Turns: turns}, nil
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

// Discard cancels the fork of the task, waits for it to leave and forgets its answer in progress. Discarding a task without
// one does nothing. The end of the task comes here through the lifecycle. The stored questions stay.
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

// detach removes the btw session of the task and returns it, or nil when it has none.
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
func (u *Btw) run(ctx context.Context, session *btwSession, turn *models.StoredBtwQuestion, id models.TaskID, cwd string, sessionID string, question models.BtwQuestion) {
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

// apply folds one event into the turn of one fork. Events for a turn that ended, or that is no longer the one being written,
// are ignored. The turn stays live, so the task stays busy, until its end is stored. The end of
// the answer is stored once it is complete; a write that keeps failing is only logged, and the question then stays streaming
// until the next start marks it failed.
func (u *Btw) apply(ctx context.Context, id models.TaskID, session *btwSession, current *models.StoredBtwQuestion, event models.BtwEvent) {
	u.mu.Lock()
	if session.live != current || current.Status != models.BtwTurnStreaming {
		u.mu.Unlock()
		return
	}
	switch event.Kind {
	case models.BtwDelta:
		current.Answer += event.Text
		u.mu.Unlock()
		return
	case models.BtwDone:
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
	saved := u.save(ctx, ended)
	u.mu.Lock()
	if !saved {
		if session.unsaved == nil {
			session.unsaved = map[string]models.StoredBtwQuestion{}
		}
		session.unsaved[ended.ID] = ended
	}
	if session.live == current {
		session.live = nil
	}
	u.mu.Unlock()
	if saved {
		u.announce(context.WithoutCancel(ctx), id)
	}
}

// save stores the end of a turn. The fork may have been cancelled, and the end must still be stored, so the write keeps
// the values of ctx but not its cancellation, and has its own bound. A failed write is retried after a pause that doubles,
// up to btwFinishAttempts writes; the pauses stop when the bound ends. It reports whether the end was stored.
func (u *Btw) save(ctx context.Context, turn models.StoredBtwQuestion) bool {
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), btwStoreTimeout)
	defer cancel()
	backoff := btwFinishBackoff
	for attempt := 1; ; attempt++ {
		err := u.questions.Finish(storeCtx, turn.ID, turn.Status, turn.Answer, turn.Error, u.clock())
		if err == nil {
			return true
		}
		if attempt >= btwFinishAttempts {
			slog.Warn("cannot store the end of a btw answer", "question_id", turn.ID, "attempts", attempt, "error", err)
			return false
		}
		timer := time.NewTimer(backoff)
		select {
		case <-storeCtx.Done():
			timer.Stop()
			slog.Warn("cannot store the end of a btw answer", "question_id", turn.ID, "attempts", attempt, "error", err)
			return false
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

// failureMessage keeps the first line of a failure, so a stack trace never reaches the page.
func failureMessage(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return btwFallbackError
	}
	return btwCapRunes(line, btwErrorRunes)
}

// btwPrompt is the text the fork receives: the header, then the answered turns of the conversation as earlier side
// questions (the last few, answers cut), then the question. Turns that failed are not history. A question that starts a
// conversation has no history, so the fork gets the question alone.
func btwPrompt(history []models.StoredBtwQuestion, question string) string {
	answered := models.BtwConversation{Turns: history}.Answered()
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
