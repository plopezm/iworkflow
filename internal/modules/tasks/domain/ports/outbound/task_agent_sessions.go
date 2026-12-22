package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
)

// TaskAgentSessions keeps the claude session id of each task: the session its main agent runs, which the btw
// questions fork. The store holds one id per task, replaced when the agent reports another, and dropped with the task.
type TaskAgentSessions interface {
	// Set stores sessionID as the session of the task, replacing the one it had.
	Set(ctx context.Context, id models.TaskID, sessionID string, at time.Time) error
	// Find returns the session of the task, and false when none is stored.
	Find(ctx context.Context, id models.TaskID) (string, bool, error)
	// Clear forgets the session of the task. Clearing a task without one does nothing.
	Clear(ctx context.Context, id models.TaskID) error
}
