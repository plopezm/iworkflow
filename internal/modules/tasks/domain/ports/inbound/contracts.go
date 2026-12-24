// Package inbound holds the contracts the tasks module exposes to its drivers (UI, runtimes, background loops).
package inbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
)

// AgentEventSink receives the events an agent emits while it runs. The runtime calls it sequentially,
// in arrival order, for each task. Failures are logged by the receiver, never returned to the runtime.
type AgentEventSink interface {
	Handle(ctx context.Context, taskID models.TaskID, event models.AgentEvent)
}

// StartTaskUseCase starts a task in backlog. The UI and the graph trigger consume it.
type StartTaskUseCase interface {
	Start(ctx context.Context, id models.TaskID) (models.Task, error)
}

// SuccessorTrigger evaluates the graph triggers and starts the tasks that can start now.
type SuccessorTrigger interface {
	// Trigger returns how many tasks were started.
	Trigger(ctx context.Context) (int, error)
}

// RateLimitedResumer resumes the tasks stopped by a provider usage limit whose retry time has come. The resume
// loop calls it on every tick; now is the instant the schedule is compared against.
type RateLimitedResumer interface {
	// Execute returns how many tasks were resumed.
	Execute(ctx context.Context, now time.Time) (int, error)
}

// PendingResultSyncer retries the node results that are still pending on the master: the copy is fetched and the node
// worktree removed. The result sync loop calls it on every tick; it returns how many tasks were synced.
type PendingResultSyncer interface {
	// Execute returns how many pending results were synced.
	Execute(ctx context.Context) (int, error)
}

// MergedTasksPruner deletes the merged tasks that finished long enough ago. The prune loop calls it on every tick;
// now is the instant the retention is counted from.
type MergedTasksPruner interface {
	// Execute returns how many tasks were deleted.
	Execute(ctx context.Context, now time.Time) (int, error)
}
