//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// ResetTask sends a task back to backlog: it stops the agent when it is alive, removes its worktree and branch,
// deletes its history (events) and clears the rest of its execution state. The status event is recorded after the
// history is deleted, so the new history starts with it.
type ResetTask struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
	runtime   outbound.AgentRuntime
	// sessions forgets the session of the task once it is back in backlog. Optional: nil forgets none.
	sessions outbound.TaskAgentSessions
}

// NewResetTask builds the use case on its ports.
func NewResetTask(lifecycle *TaskLifecycle, worktrees outbound.Worktree, runtime outbound.AgentRuntime) *ResetTask {
	return &ResetTask{lifecycle: lifecycle, worktrees: worktrees, runtime: runtime}
}

// SetAgentSessions makes the reset forget the session of its task: the task starts over with a new one.
func (u *ResetTask) SetAgentSessions(sessions outbound.TaskAgentSessions) {
	u.sessions = sessions
}

// Execute resets the task. It fails, changing nothing, when the task is missing or its status does not allow a reset.
// When the worktree cannot be removed, the history is left untouched.
func (u *ResetTask) Execute(ctx context.Context, id models.TaskID) error {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return err
	}
	if !task.Status.CanReset() {
		return invalidState("restablecer", task.Status)
	}
	// Stop runs even when the agent is not alive: a terminal-mode agent whose program ended still keeps its session,
	// which the page would restore on the next start. Stop is a no-op for a task without a runtime.
	if err := u.runtime.Stop(ctx, id); err != nil {
		return err
	}
	// Remove tolerates a worktree or a branch that no longer exist (for example after a discard).
	if err := u.lifecycle.RemoveWorktrees(ctx, u.worktrees, task); err != nil {
		return err
	}
	reset, err := u.lifecycle.Repository().ResetToBacklog(ctx, id)
	if err != nil {
		return err
	}
	if !reset {
		return u.lifecycle.Conflict(ctx, id, "restablecer")
	}
	u.lifecycle.sessionBook.forget(ctx, u.sessions, id)
	u.lifecycle.notifySessionDropped(ctx, id)
	// The events are already deleted: the status event is recorded after so open clients refresh and the new
	// history starts with it.
	return u.lifecycle.NotifyStatus(ctx, id, models.StatusBacklog, nil)
}
