package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
)

// ResultSyncState keeps, durably, which finished node tasks still await their master copy and the node cleanup (S10).
// A task is pending from the moment its work is committed on the node until the master holds the copy and the node has
// removed its worktree. The state survives a restart of the master, so the retry can find the task.
type ResultSyncState interface {
	// MarkResultPending records that the result of the task is not yet confirmed on the master. since is the instant the
	// pending state began. Marking a task that is already pending keeps its state.
	MarkResultPending(ctx context.Context, id models.TaskID, since time.Time) error
	// ClearResultPending records that the master holds the copy and the node cleaned up. Clearing a task that is not
	// pending is not an error.
	ClearResultPending(ctx context.Context, id models.TaskID) error
	// ListResultPending returns the tasks whose result is pending.
	ListResultPending(ctx context.Context) ([]models.Task, error)
}
