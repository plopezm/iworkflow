package application

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// ListTaskProjects returns the editable projects of a task with their base branch, in the stored order.
type ListTaskProjects struct {
	projects outbound.TaskProjectRepository
}

// NewListTaskProjects builds the use case.
func NewListTaskProjects(projects outbound.TaskProjectRepository) *ListTaskProjects {
	return &ListTaskProjects{projects: projects}
}

// Execute returns the editable projects of the task; a task without any gets an empty list.
func (u *ListTaskProjects) Execute(ctx context.Context, id models.TaskID) ([]models.TaskProject, error) {
	return u.projects.ListByTask(ctx, id) //nolint:wrapcheck // the port error text is user-visible
}
