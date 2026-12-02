//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"log/slog"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// WorktreeRemover removes the worktree and the branch of a task, and the container of a multi-project task. It is the
// removal part of the git port; the adapter satisfies it.
type WorktreeRemover interface {
	Remove(ctx context.Context, repo string, path string, branch string) error
	RemoveContainer(ctx context.Context, path string) error
}

// DeleteWorkspaceTasks is the tasks side of deleting a workspace. It works in this order: refuse when a
// task is active, remove the worktrees and branches of the closed tasks (best effort), delete the rows in
// one transaction, and delete the attachment folders. Nothing is removed when a task is active.
type DeleteWorkspaceTasks struct {
	lifecycle *TaskLifecycle
	worktrees WorktreeRemover
	storage   outbound.AttachmentStorage
	runtime   outbound.AgentRuntime
}

// SetRuntime sets the runtime whose leftover sessions are released for each deleted task (an ended terminal-mode
// agent keeps its session). Optional: without one nothing is released.
func (u *DeleteWorkspaceTasks) SetRuntime(runtime outbound.AgentRuntime) {
	u.runtime = runtime
}

// NewDeleteWorkspaceTasks builds the use case.
func NewDeleteWorkspaceTasks(lifecycle *TaskLifecycle, worktrees WorktreeRemover, storage outbound.AttachmentStorage) *DeleteWorkspaceTasks {
	return &DeleteWorkspaceTasks{lifecycle: lifecycle, worktrees: worktrees, storage: storage}
}

// DeleteAll deletes the workspace tasks. The workspace id is a plain string: the tasks module does not
// import the workspaces module.
func (u *DeleteWorkspaceTasks) DeleteAll(ctx context.Context, workspaceID string) error {
	tasks, err := u.lifecycle.Repository().List(ctx, &workspaceID)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if !task.Status.IsInactive() {
			return werrors.WorkspaceHasActiveTasks()
		}
	}
	u.stopRuntimes(ctx, tasks)
	u.cleanupClosed(ctx, workspaceID, tasks)
	ids, deleted, err := u.lifecycle.Repository().DeleteInactiveByWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	if !deleted {
		return werrors.WorkspaceHasActiveTasks()
	}
	for _, id := range ids {
		if err := u.storage.DeleteTaskDir(ctx, id); err != nil {
			slog.Warn("could not delete the attachments of a deleted task", "task_id", id.String(), "error", err)
		}
		if err := u.lifecycle.NotifyRemoved(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// stopRuntimes releases the session an ended agent may still keep. A failure never blocks the deletion.
func (u *DeleteWorkspaceTasks) stopRuntimes(ctx context.Context, tasks []models.Task) {
	if u.runtime == nil {
		return
	}
	for _, task := range tasks {
		if err := u.runtime.Stop(ctx, task.ID); err != nil {
			slog.Warn("could not release the session of the task", "task_id", task.ID.String(), "error", err)
		}
	}
}

// cleanupClosed removes the worktree and the branch of each closed task that has a branch. A failure never
// blocks the deletion. The workspace path comes from the workspace itself, never from the task.
func (u *DeleteWorkspaceTasks) cleanupClosed(ctx context.Context, workspaceID string, tasks []models.Task) {
	closed := make([]models.Task, 0, len(tasks))
	for _, task := range tasks {
		if task.Status.IsClosed() && task.Branch != "" {
			closed = append(closed, task)
		}
	}
	if len(closed) == 0 {
		return
	}
	if _, err := u.lifecycle.Workspace(ctx, workspaceID); err != nil {
		slog.Warn("could not resolve the workspace; worktree cleanup is skipped", "workspace_id", workspaceID, "error", err)
		return
	}
	for _, task := range closed {
		if err := u.lifecycle.RemoveWorktrees(ctx, u.worktrees, task); err != nil {
			slog.Warn("could not clean up the task worktree", "task_id", task.ID.String(), "error", err)
		}
	}
}
