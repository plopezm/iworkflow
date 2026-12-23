//nolint:wrapcheck // Port errors are returned unwrapped: their text is user-visible, as in the other worktree use cases.
package application

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// WorkspaceDirty tells whether the local repository of a workspace has uncommitted changes. A task that runs on an
// irelay node receives only the committed code, so the task form warns about them. The check never blocks anything.
type WorkspaceDirty struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
}

// NewWorkspaceDirty builds the use case.
func NewWorkspaceDirty(lifecycle *TaskLifecycle, worktrees outbound.Worktree) *WorkspaceDirty {
	return &WorkspaceDirty{lifecycle: lifecycle, worktrees: worktrees}
}

// Execute reports whether the repository of the workspace has uncommitted changes to its tracked files.
func (u *WorkspaceDirty) Execute(ctx context.Context, workspaceID string) (bool, error) {
	workspace, err := u.lifecycle.Workspace(ctx, workspaceID)
	if err != nil {
		return false, err
	}
	return u.worktrees.DirtyTree(ctx, workspace.Path)
}
