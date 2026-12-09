package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/open_with/domain/models"
	"iworkflow/internal/modules/open_with/domain/ports/outbound"
)

// ListProjects lists the editable projects of a task, the ones an application can be opened in.
type ListProjects struct {
	worktrees outbound.WorktreeLookup
}

// NewListProjects builds the use case.
func NewListProjects(worktrees outbound.WorktreeLookup) *ListProjects {
	return &ListProjects{worktrees: worktrees}
}

// Execute returns the editable projects of the task; an unknown task or one without worktree is
// errors.ErrWorktreeNotFound.
func (u *ListProjects) Execute(ctx context.Context, taskID string) ([]models.Project, error) {
	projects, err := u.worktrees.Projects(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return projects, nil
}
