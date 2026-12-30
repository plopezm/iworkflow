package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// ModelSnapshotRepositoryPort stores the last good model list of each runtime.
type ModelSnapshotRepositoryPort interface {
	// Delete removes the snapshot of runtime. A runtime with no snapshot is not an error.
	Delete(ctx context.Context, runtime models.AgentRuntime) error
	// Find returns the snapshot of runtime; found is false when none was stored yet.
	Find(ctx context.Context, runtime models.AgentRuntime) (snapshot models.ModelSnapshot, found bool, err error)
	// SaveSuccess replaces the list of runtime and clears its error.
	SaveSuccess(ctx context.Context, runtime models.AgentRuntime, bin string, list []models.ModelRef, at time.Time) error
	// SaveFailure records the error and keeps the last good list.
	SaveFailure(ctx context.Context, runtime models.AgentRuntime, message string, at time.Time) error
}
