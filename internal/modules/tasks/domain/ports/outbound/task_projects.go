package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// TaskProjectRepository stores the additional editable projects of a task.
type TaskProjectRepository interface {
	// Replace stores exactly projects as the additional projects of the task, in one transaction. An empty list
	// clears them. Nothing changes when any row fails (a missing task or workspace is one such failure).
	Replace(ctx context.Context, taskID models.TaskID, projects []models.TaskProject) error
	// ListByTask returns the projects in the stored order.
	ListByTask(ctx context.Context, taskID models.TaskID) ([]models.TaskProject, error)
}
