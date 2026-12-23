//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// HandleAgentEvent records every event of an agent and applies the status transitions and the usage
// limit schedule that the event provokes. It is the receiver of the runtime events.
type HandleAgentEvent struct {
	lifecycle *TaskLifecycle
	clock     Clock
	// guard marks the agents being stopped on purpose, whose exit is dropped. Optional: nil drops nothing.
	guard *RestartGuard
	// onIdle is told when a task becomes idle. Optional. It runs on the event worker, so it must not block.
	onIdle func(models.TaskID)
	// retries marks the agents the usage-limit sweep restarted. Optional: nil never reschedules an exit.
	retries *RetryWatch
	// toaster shows the notices of terminal-mode tasks, which the transcript does not render. Optional: nil shows none.
	toaster outbound.TaskToaster
	// shownToasts coalesces the identical notices of a task.
	shownToasts *noticeCoalescer
	// sessions keeps the claude session of each task. Optional: nil keeps no session.
	sessions outbound.TaskAgentSessions
	// sessionMu guards unsavedSessions.
	sessionMu sync.Mutex
	// unsavedSessions holds the session of each task whose write failed for good: the next event of the task writes it again.
	unsavedSessions map[models.TaskID]string
}

// NewHandleAgentEvent builds the use case.
func NewHandleAgentEvent(lifecycle *TaskLifecycle, clock Clock) *HandleAgentEvent {
	return &HandleAgentEvent{lifecycle: lifecycle, clock: clock, shownToasts: newNoticeCoalescer(toastCoalesceWindow)}
}

// SetToaster makes the use case show the notices of terminal-mode tasks as toasts. Chat-mode tasks show none.
func (u *HandleAgentEvent) SetToaster(toaster outbound.TaskToaster) {
	u.toaster = toaster
}

// SetAgentSessions makes the use case keep the session each agent reports for its task, so the btw questions fork it.
func (u *HandleAgentEvent) SetAgentSessions(sessions outbound.TaskAgentSessions) {
	u.sessions = sessions
}

// SetRestartGuard makes the use case drop the exit of the agents the guard marks, because they are restarted on purpose.
func (u *HandleAgentEvent) SetRestartGuard(guard *RestartGuard) {
	u.guard = guard
}

// SetRetryWatch makes the use case put a task back on the retry schedule when its agent exits inside a retry window.
func (u *HandleAgentEvent) SetRetryWatch(watch *RetryWatch) {
	u.retries = watch
}

// SetIdleHook sets the function told each time a task becomes idle after an event.
func (u *HandleAgentEvent) SetIdleHook(hook func(models.TaskID)) {
	u.onIdle = hook
}

// Execute records the event and applies the changes it provokes. Non-persistent events are published
// without loading the task. The exit of an agent that is being restarted on purpose is dropped entirely: it is
// neither recorded nor published, and the task keeps its status.
func (u *HandleAgentEvent) Execute(ctx context.Context, id models.TaskID, event models.AgentEvent) error {
	u.retryUnsavedSession(ctx, id)
	if _, exited := event.(models.ProcessExited); exited && u.guard.Active(id) {
		return nil
	}
	if changed, reported := event.(models.AgentSessionChanged); reported {
		return u.keepSession(ctx, id, changed.SessionID)
	}
	var task *models.Task
	if event.IsPersistent() {
		loaded, err := u.lifecycle.Load(ctx, id)
		if err != nil {
			return err
		}
		task = &loaded
	}
	var next models.TaskStatus
	var nextError *string
	hasNext := false
	if task != nil {
		next, nextError, hasNext = task.Status.AfterAgentEvent(event)
	}
	var usageLimit *models.UsageLimitState
	if task != nil {
		usageLimit = u.usageLimitAfter(task, event)
		// An agent the sweep restarted that exits before completing a turn goes back to rate-limited, never to
		// interrupted: the sweep only retries rate-limited tasks, so interrupting would end the retries. Other
		// exits (finish, discard, reset, a crash) are outside the window and keep their meaning.
		if exit, exited := event.(models.ProcessExited); exited && task.Status.HasLiveAgent() && task.UsageLimit.Attempts > 0 && u.retries.Active(id) {
			message := "el agente terminó antes de resolver el límite de uso (" + exitDescription(exit.Code) + ")"
			next, nextError, hasNext = models.StatusRateLimited, &message, true
			state := task.UsageLimit.AfterHit(nil, u.clock())
			usageLimit = &state
		}
	}
	// The window ends with the first settled turn, the limit being hit again, or the exit of the agent.
	switch event.(type) {
	case models.RunSettled, models.UsageLimitReached, models.ProcessExited:
		u.retries.Close(id)
	}
	if err := u.lifecycle.Record(ctx, id, event); err != nil {
		return err
	}
	if notice, isNotice := event.(models.Notice); isNotice && task != nil {
		u.toastTerminalNotice(ctx, task, notice)
	}
	if hasNext {
		if err := u.lifecycle.Transition(ctx, id, next, nextError); err != nil {
			return err
		}
	}
	if usageLimit != nil {
		if err := u.lifecycle.Repository().SetUsageLimit(ctx, id, *usageLimit); err != nil {
			return err
		}
	}
	// hasNext implies a loaded task. The hook runs only when this event made the task idle.
	if hasNext && next == models.StatusIdle && task.Status != models.StatusIdle && u.onIdle != nil {
		u.onIdle(id)
	}
	return nil
}

// keepSession stores the session the agent reported for its task. The session is not an event of the task: nothing is
// recorded or published for it. A write that fails for good is kept, and the next event of the task writes it again.
func (u *HandleAgentEvent) keepSession(ctx context.Context, id models.TaskID, sessionID string) error {
	if u.sessions == nil {
		return nil
	}
	err := storeSession(ctx, u.sessions, id, sessionID, u.clock())
	u.setUnsavedSession(id, sessionID, err != nil)
	return err
}

// retryUnsavedSession writes again the session of the task whose last write failed for good. It runs before each event of
// the task, so a session is not lost to a store that was down for a moment. A write that still fails is kept for the next event.
func (u *HandleAgentEvent) retryUnsavedSession(ctx context.Context, id models.TaskID) {
	if u.sessions == nil {
		return
	}
	sessionID, unsaved := u.unsavedSession(id)
	if !unsaved {
		return
	}
	err := storeSession(ctx, u.sessions, id, sessionID, u.clock())
	u.setUnsavedSession(id, sessionID, err != nil)
	if err != nil {
		slog.Warn("could not store the agent session", "task_id", id.String(), "error", err)
	}
}

// unsavedSession returns the session of the task that is still waiting to be stored, if any.
func (u *HandleAgentEvent) unsavedSession(id models.TaskID) (string, bool) {
	u.sessionMu.Lock()
	defer u.sessionMu.Unlock()
	sessionID, unsaved := u.unsavedSessions[id]
	return sessionID, unsaved
}

// setUnsavedSession keeps the session of the task as waiting to be stored, or forgets it once it is stored.
func (u *HandleAgentEvent) setUnsavedSession(id models.TaskID, sessionID string, unsaved bool) {
	u.sessionMu.Lock()
	defer u.sessionMu.Unlock()
	if !unsaved {
		delete(u.unsavedSessions, id)
		return
	}
	if u.unsavedSessions == nil {
		u.unsavedSessions = make(map[models.TaskID]string)
	}
	u.unsavedSessions[id] = sessionID
}

// toastTerminalNotice shows the notice as a toast when its task is in terminal mode and the same text was not shown
// a moment ago. It runs after the notice is recorded, so a toast never precedes its transcript entry.
func (u *HandleAgentEvent) toastTerminalNotice(ctx context.Context, task *models.Task, notice models.Notice) {
	if u.toaster == nil || u.lifecycle.EffectiveViewMode(ctx, *task) != models.AgentViewModeTerminal {
		return
	}
	text := terminalNoticeText(task.Title, notice.Message)
	if text == "" || !u.shownToasts.admit(task.ID, text, u.clock()) {
		return
	}
	u.toaster.ShowToast(text)
}

// usageLimitAfter returns the new resume schedule the event provokes, if any: a usage limit computes it
// with backoff, and a normal turn that completes resets the attempts.
func (u *HandleAgentEvent) usageLimitAfter(task *models.Task, event models.AgentEvent) *models.UsageLimitState {
	now := u.clock()
	switch typed := event.(type) {
	case models.UsageLimitReached:
		if !task.Status.HasLiveAgent() {
			return nil
		}
		var resetsAt *time.Time
		if typed.ResetsAt != nil {
			if parsed, ok := models.FromEpochSecs(*typed.ResetsAt); ok {
				resetsAt = &parsed
			}
		}
		state := task.UsageLimit.AfterHit(resetsAt, now)
		return &state
	case models.RunSettled:
		// A late settle of the turn that hit the limit does not count as a success.
		if task.UsageLimit.Attempts > 0 && task.Status != models.StatusRateLimited {
			state := models.UsageLimitState{}
			return &state
		}
		return nil
	default:
		return nil
	}
}

// Handle implements the runtime sink: a failure is logged, never returned to the runtime.
func (u *HandleAgentEvent) Handle(ctx context.Context, taskID models.TaskID, event models.AgentEvent) {
	if err := u.Execute(ctx, taskID, event); err != nil {
		slog.Warn("could not record the agent event", "task_id", taskID.String(), "error", err)
	}
}

// AnswerDialog answers a dialog the agent opened and records it as resolved.
type AnswerDialog struct {
	lifecycle *TaskLifecycle
	runtime   outbound.AgentRuntime
}

// NewAnswerDialog builds the use case.
func NewAnswerDialog(lifecycle *TaskLifecycle, runtime outbound.AgentRuntime) *AnswerDialog {
	return &AnswerDialog{lifecycle: lifecycle, runtime: runtime}
}

// Execute forwards the answer to the agent, then records the resolution. It needs a live agent that
// declares dialogs.
func (u *AnswerDialog) Execute(ctx context.Context, id models.TaskID, dialogID string, answer models.DialogAnswer) error {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return err
	}
	if !task.Status.HasLiveAgent() {
		return invalidState("responder diálogo", task.Status)
	}
	if !u.runtime.IsRunning(ctx, id) {
		return werrors.AgentNotRunning()
	}
	if !u.runtime.Capabilities(id).Dialogs {
		return werrors.Unsupported("el agente no soporta diálogos interactivos")
	}
	if err := u.runtime.Send(ctx, id, models.AnswerDialogCommand{DialogID: dialogID, Answer: answer}); err != nil {
		return err
	}
	if err := u.lifecycle.Record(ctx, id, models.DialogResolved{DialogID: dialogID}); err != nil {
		return fmt.Errorf("%w: %w", werrors.AnswerNotRecorded(), err)
	}
	return nil
}

// GetTaskSubagents lists the subagents of a task (last known state); NotFound when the task does not exist.
type GetTaskSubagents struct {
	lifecycle *TaskLifecycle
	runtime   outbound.AgentRuntime
}

// NewGetTaskSubagents builds the use case.
func NewGetTaskSubagents(lifecycle *TaskLifecycle, runtime outbound.AgentRuntime) *GetTaskSubagents {
	return &GetTaskSubagents{lifecycle: lifecycle, runtime: runtime}
}

// Execute returns the subagents the runtime knows for the task.
func (u *GetTaskSubagents) Execute(ctx context.Context, id models.TaskID) ([]models.SubagentTask, error) {
	if _, err := u.lifecycle.Load(ctx, id); err != nil {
		return nil, err
	}
	return u.runtime.Subagents(ctx, id), nil
}

// exitDescription describes the exit code of an agent for the status detail.
func exitDescription(code *int32) string {
	if code == nil {
		return "sin código"
	}
	return fmt.Sprintf("código %d", *code)
}
