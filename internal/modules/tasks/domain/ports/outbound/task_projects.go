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
	// MarkMerged records that the branch of the project was integrated, with the commit range it had (nil when not
	// captured). It is idempotent. A project the task does not have is an error.
	MarkMerged(ctx context.Context, taskID models.TaskID, workspaceID string, rng *models.DiffRange) error
	// RecordRange stores the commit range of the project without marking it merged. It is idempotent. A project the
	// task does not have is an error, and nothing changes.
	RecordRange(ctx context.Context, taskID models.TaskID, workspaceID string, rng models.DiffRange) error
	// ClearRange drops the commit range of the project and leaves its merged flag alone. It is idempotent. A project the
	// task does not have is an error, and nothing changes.
	ClearRange(ctx context.Context, taskID models.TaskID, workspaceID string) error
}
