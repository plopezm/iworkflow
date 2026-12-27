//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// TaskLifecycle is the shared operations of the use cases: loading tasks, changing their status and
// recording events (persisting the relevant ones and publishing them live).
type TaskLifecycle struct {
	repository outbound.TaskRepository
	publisher  outbound.TaskEventPublisher
	workspaces outbound.WorkspaceLookup
	clock      Clock
	// viewModes gives the default agent mode of the user. Nil means chat.
	viewModes outbound.AgentViewModeDefault
	// runtimes gives the default agent of the user, which a task without its own agent runs. Nil means none.
	runtimes outbound.AgentRuntimeDefault
	// taskProjects gives the additional editable projects of a task. Nil means every task is single-project.
	taskProjects outbound.TaskProjectRepository
	// results holds the master copies of the node tasks. Nil means no node result is kept on this master.
	results outbound.NodeResults
	// turns serializes the steps that change the node worktree of a task: the result sync and the resume or new session.
	turns taskTurns
	// endListeners are told when a task ends (see endsTask) and when it is removed. They run before the event is
	// published, so a client that refetches on the event already finds the ended state.
	endListeners []func(id models.TaskID)
	// dropListeners are told when a task drops the agent session it had: it was discarded, reset to backlog, or starts a
	// new session. Their btw questions are deleted with it.
	dropListeners []func(ctx context.Context, id models.TaskID)
	// sessionBook holds the sessions whose write failed for good. It is shared by every use case of the task lifecycle.
	sessionBook sessionBook
}

// NewTaskLifecycle builds the lifecycle on its ports.
func NewTaskLifecycle(repository outbound.TaskRepository, publisher outbound.TaskEventPublisher, workspaces outbound.WorkspaceLookup, clock Clock) *TaskLifecycle {
	return &TaskLifecycle{repository: repository, publisher: publisher, workspaces: workspaces, clock: clock}
}

// OnTaskEnded registers a listener of the end of tasks: it is told when a task finishes, merges, is discarded, is reset
// to backlog, or is removed. Every listener is told, so features share the hook. Register them while the use cases are
// wired, before any of them runs.
func (l *TaskLifecycle) OnTaskEnded(listener func(id models.TaskID)) {
	l.endListeners = append(l.endListeners, listener)
}

// OnSessionDropped registers a listener of the end of an agent session: a discarded or reset task, or one that starts a
// new session. Each use case calls it only once its action succeeded, so a failed action drops nothing.
func (l *TaskLifecycle) OnSessionDropped(listener func(ctx context.Context, id models.TaskID)) {
	l.dropListeners = append(l.dropListeners, listener)
}

// notifySessionDropped tells the listeners that the session of the task was dropped. The action already succeeded, so
// its follow-up runs even when the request was cancelled, and within the listener timeout.
func (l *TaskLifecycle) notifySessionDropped(ctx context.Context, id models.TaskID) {
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenerTimeout)
	defer cancel()
	for _, listener := range l.dropListeners {
		listener(bounded, id)
	}
}

// endsTask tells whether a task in this status has ended for the features that follow it, such as the btw thread: it is
// back in backlog, awaiting review after its finish, or merged or discarded. A task that keeps running has not ended.
func endsTask(status models.TaskStatus) bool {
	return status == models.StatusBacklog || status == models.StatusAwaitingReview || status.IsClosed()
}

func (l *TaskLifecycle) notifyEnded(id models.TaskID) {
	for _, listener := range l.endListeners {
		listener(id)
	}
}

// WithViewModes sets where the default agent mode of the user is read from, and returns the lifecycle. Without it
// every task that follows the default shows as a chat.
func (l *TaskLifecycle) WithViewModes(viewModes outbound.AgentViewModeDefault) *TaskLifecycle {
	l.viewModes = viewModes
	return l
}

// WithDefaultRuntime sets where the default agent of the user is read from, and returns the lifecycle. Without it a task
// with no agent of its own is not taken for a codex task.
func (l *TaskLifecycle) WithDefaultRuntime(runtimes outbound.AgentRuntimeDefault) *TaskLifecycle {
	l.runtimes = runtimes
	return l
}

// codexRuntime is the identifier of the Codex runtime, whose tasks run only in the terminal for now.
const codexRuntime = "codex"

// effectiveRuntime is the agent the task runs: its own, else the default agent of the user. A failed read is logged and
// gives none, so the task is not taken for a codex task.
func (l *TaskLifecycle) effectiveRuntime(ctx context.Context, task models.Task) string {
	if task.Agent.Runtime != nil {
		return task.Agent.Runtime.String()
	}
	if l.runtimes == nil {
		return ""
	}
	runtime, err := l.runtimes.DefaultRuntime(ctx)
	if err != nil {
		slog.Warn("cannot read the default agent; the task is not shown as a codex task", "task_id", task.ID.String(), "error", err)
		return ""
	}
	return runtime
}

// EffectiveViewMode returns the view mode the task is shown and launched with: its own choice, or, when it has
// none, the default agent mode of the user read now, so changing the default reaches every task that follows it.
// A failed or unknown read is logged and gives chat, so a damaged preference never blocks a task.
func (l *TaskLifecycle) EffectiveViewMode(ctx context.Context, task models.Task) models.AgentViewMode {
	// codex has no chat yet: its tasks run, and are shown, in their terminal, whatever mode was given. The agent is the
	// task's own or, without one, the default agent of the user, which is the one the launch resolves to.
	if l.effectiveRuntime(ctx, task) == codexRuntime {
		return models.AgentViewModeTerminal
	}
	if own, ok := models.ParseAgentViewMode(string(task.ViewMode)); ok && strings.TrimSpace(string(task.ViewMode)) != "" {
		return own
	}
	if l.viewModes == nil {
		return models.AgentViewModeChat
	}
	mode, err := l.viewModes.Default(ctx)
	if err != nil {
		slog.Warn("cannot read the default agent mode; the task uses chat", "task_id", task.ID.String(), "error", err)
		return models.AgentViewModeChat
	}
	parsed, ok := models.ParseAgentViewMode(string(mode))
	if !ok {
		return models.AgentViewModeChat
	}
	return parsed
}

// Repository gives the use cases the repository for their conditional writes.
func (l *TaskLifecycle) Repository() outbound.TaskRepository {
	return l.repository
}

// Load returns the task, or NotFound when it does not exist.
func (l *TaskLifecycle) Load(ctx context.Context, id models.TaskID) (models.Task, error) {
	found, err := l.repository.Find(ctx, id)
	if err != nil {
		return models.Task{}, err
	}
	if found == nil {
		return models.Task{}, werrors.NotFound(id.String())
	}
	return *found, nil
}

// Conflict is the error of a conditional operation that did not apply (the repository returned false):
// it reloads the task to tell "it no longer exists" from "its status changed".
func (l *TaskLifecycle) Conflict(ctx context.Context, id models.TaskID, operation string) error {
	task, err := l.Load(ctx, id)
	if err != nil {
		return err
	}
	return invalidState(operation, task.Status)
}

// invalidState is the error of an operation that is not allowed in the current status.
func invalidState(operation string, status models.TaskStatus) error {
	return werrors.InvalidState(operation, status.String())
}

// Workspace returns the workspace of a task, or WorkspaceNotFound.
func (l *TaskLifecycle) Workspace(ctx context.Context, workspaceID string) (models.WorkspaceRef, error) {
	found, err := l.workspaces.Find(ctx, workspaceID)
	if err != nil {
		return models.WorkspaceRef{}, err
	}
	if found == nil {
		return models.WorkspaceRef{}, werrors.WorkspaceNotFound(workspaceID)
	}
	return *found, nil
}

// EffectiveAgent returns the agent options a launch of the task uses: the options of the task, with the
// default agent of its workspace as the runtime when the task sets none. A workspace that cannot be read, or
// one without a valid default, leaves the options untouched, so the launch falls back to the chosen agent.
func (l *TaskLifecycle) EffectiveAgent(ctx context.Context, task models.Task) models.TaskAgentOptions {
	agent := task.Agent
	if agent.Runtime != nil {
		return agent
	}
	workspace, err := l.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		slog.Warn("could not read the workspace to resolve its default agent; the chosen agent is used", "task_id", task.ID.String(), "workspace_id", task.WorkspaceID, "error", err)
		return agent
	}
	if workspace.DefaultRuntime == nil {
		return agent
	}
	runtime, err := models.ParseRuntimeID(*workspace.DefaultRuntime)
	if err != nil {
		slog.Warn("the default agent of the workspace is not valid; the chosen agent is used", "task_id", task.ID.String(), "workspace_id", task.WorkspaceID, "runtime", *workspace.DefaultRuntime, "error", err)
		return agent
	}
	agent.Runtime = &runtime
	return agent
}

// PinAgent stores the runtime the workspace default chose in a task that has none of its own, once the agent was
// started with it, so a later change of the default does not switch the agent of a session that already ran. A
// failed launch pins nothing. A failed store is only logged.
func (l *TaskLifecycle) PinAgent(ctx context.Context, task models.Task, agent models.TaskAgentOptions) {
	if task.Agent.Runtime != nil || agent.Runtime == nil {
		return
	}
	if err := l.repository.PinAgentRuntime(ctx, task.ID, agent.Runtime.String()); err != nil {
		slog.Warn("could not store the launch agent in the task", "task_id", task.ID.String(), "runtime", agent.Runtime.String(), "error", err)
	}
}

// Transition applies a status and records it as an event. Leaving the live statuses drops the dialogs
// that were pending.
func (l *TaskLifecycle) Transition(ctx context.Context, id models.TaskID, status models.TaskStatus, errorText *string) error {
	if err := l.repository.UpdateStatus(ctx, id, status, errorText); err != nil {
		return err
	}
	if endsTask(status) {
		l.notifyEnded(id)
	}
	if !status.HasLiveAgent() {
		if err := l.repository.ClearPendingDialogs(ctx, id); err != nil {
			return err
		}
	}
	return l.emit(ctx, id, models.StatusKind(status, errorText))
}

// NotifyStatus records and publishes a status change the caller already applied through a conditional
// update (for example ClaimForStart or RevertStartClaim). Unlike Transition, it does not write the status again.
func (l *TaskLifecycle) NotifyStatus(ctx context.Context, id models.TaskID, status models.TaskStatus, errorText *string) error {
	if endsTask(status) {
		l.notifyEnded(id)
	}
	return l.emit(ctx, id, models.StatusKind(status, errorText))
}

// Record records an event of the agent. The pending dialogs and the subagent counters are updated
// before the event is persisted and published, so a client that refetches on the event already sees
// the new state.
func (l *TaskLifecycle) Record(ctx context.Context, id models.TaskID, event models.AgentEvent) error {
	if err := l.syncPendingDialogs(ctx, id, event); err != nil {
		return err
	}
	if changed, ok := event.(models.SubagentsChanged); ok {
		if err := l.repository.SetSubagentActivity(ctx, id, models.NewSubagentActivity(changed.Active, changed.Waiting)); err != nil {
			return err
		}
	}
	return l.emit(ctx, id, models.AgentEventKind{Event: event})
}

func (l *TaskLifecycle) syncPendingDialogs(ctx context.Context, id models.TaskID, event models.AgentEvent) error {
	switch typed := event.(type) {
	case models.DialogRequested:
		var expiresAt *time.Time
		if typed.Request.TimeoutMS != nil {
			deadline := l.clock().Add(time.Duration(*typed.Request.TimeoutMS) * time.Millisecond)
			expiresAt = &deadline
		}
		return l.repository.AddPendingDialog(ctx, id, models.NewPendingDialog(typed.Request.ID, expiresAt))
	case models.DialogResolved:
		return l.repository.RemovePendingDialog(ctx, id, typed.DialogID)
	default:
		return nil
	}
}

// NotifyChanged tells the board that a backlog task was edited (ephemeral, not persisted).
func (l *TaskLifecycle) NotifyChanged(ctx context.Context, id models.TaskID) error {
	return l.emit(ctx, id, models.ChangedEventKind{})
}

// NotifyBtwQuestionsChanged tells the open lists of the btw questions of a task that one was stored or answered (ephemeral,
// not persisted).
func (l *TaskLifecycle) NotifyBtwQuestionsChanged(ctx context.Context, id models.TaskID) error {
	return l.emit(ctx, id, models.BtwQuestionsChangedEventKind{})
}

// NotifyRemoved tells the board that a backlog task was deleted (ephemeral, not persisted).
func (l *TaskLifecycle) NotifyRemoved(ctx context.Context, id models.TaskID) error {
	l.notifyEnded(id)
	return l.emit(ctx, id, models.RemovedEventKind{})
}

func (l *TaskLifecycle) emit(ctx context.Context, id models.TaskID, kind models.TaskEventKind) error {
	var event models.TaskEvent
	if kind.IsPersistent() {
		stored, err := l.repository.AppendEvent(ctx, id, kind)
		if err != nil {
			return err
		}
		event = stored
	} else {
		event = models.EphemeralTaskEvent(id, kind, l.clock())
	}
	l.publisher.Publish(event)
	return nil
}
