package outbound

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
)

// TaskSourceLookup resolves a task into what the code hosting module needs. The tasks module
// implements it; the composition root adapts it.
type TaskSourceLookup interface {
	// Find returns nil and no error when the task does not exist or has no branch yet.
	Find(ctx context.Context, taskID string) (*models.TaskSource, error)
	// FindFor is Find for one repository of a multi-project task: the source has the path and the base branch of the
	// project of workspaceID and the branch of the task. An empty workspaceID is Find. It returns nil and no error when
	// the task does not exist, has no branch yet, or has no such project.
	FindFor(ctx context.Context, taskID string, workspaceID string) (*models.TaskSource, error)
}
