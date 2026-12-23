// Package resolver adapts the terminal path ports to lookups injected by the composition root.
//
// The terminal module cannot import the workspaces or tasks modules. The composition root (internal/app)
// builds these functions over the other modules' use cases, which is the only place where both meet.
package resolver

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
)

// WorkspaceResolver looks a workspace up. It returns (nil, nil) when the workspace does not exist.
type WorkspaceResolver func(ctx context.Context, workspaceID uuid.UUID) (*models.WorkspaceTarget, error)

// TaskResolver looks a task up. It returns (nil, nil) when the task does not exist or has no worktree.
type TaskResolver func(ctx context.Context, taskID uuid.UUID) (*models.TaskTarget, error)

// WorkspacePathAdapter implements outbound.WorkspacePathPort on top of a WorkspaceResolver.
type WorkspacePathAdapter struct {
	resolve WorkspaceResolver
}

// NewWorkspacePathAdapter builds the adapter.
func NewWorkspacePathAdapter(resolve WorkspaceResolver) *WorkspacePathAdapter {
	return &WorkspacePathAdapter{resolve: resolve}
}

// Resolve maps a missing workspace to ErrWorkspaceNotFound and a lookup failure to a pty error.
func (a *WorkspacePathAdapter) Resolve(ctx context.Context, workspaceID uuid.UUID) (models.WorkspaceTarget, error) {
	found, err := a.resolve(ctx, workspaceID)
	if err != nil {
		return models.WorkspaceTarget{}, terminalerrors.Pty(err) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	if found == nil {
		return models.WorkspaceTarget{}, terminalerrors.ErrWorkspaceNotFound
	}
	return *found, nil
}

// TaskPathAdapter implements outbound.TaskPathPort on top of a TaskResolver.
type TaskPathAdapter struct {
	resolve TaskResolver
}

// NewTaskPathAdapter builds the adapter.
func NewTaskPathAdapter(resolve TaskResolver) *TaskPathAdapter {
	return &TaskPathAdapter{resolve: resolve}
}

// Resolve maps a missing task to ErrTaskNotFound and a lookup failure to a pty error.
func (a *TaskPathAdapter) Resolve(ctx context.Context, taskID uuid.UUID) (models.TaskTarget, error) {
	found, err := a.resolve(ctx, taskID)
	if err != nil {
		return models.TaskTarget{}, terminalerrors.Pty(err) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	if found == nil {
		return models.TaskTarget{}, terminalerrors.ErrTaskNotFound
	}
	return *found, nil
}

// NodeFolder returns the folder of a task worktree on its irelay node: the worktree relative to root, the folder this PC
// keeps worktrees in, with forward slashes, which is the form the node takes on the wire. A worktree outside root, or root
// itself, has no node folder and is an error.
func NodeFolder(root string, path string) (string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("the worktree %s is outside the worktrees folder", path)
	}
	return filepath.ToSlash(rel), nil
}
