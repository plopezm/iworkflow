package outbound

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// ModelFetchPort asks the executable of a runtime for its models right now, without any cache. It is slow (it
// starts the agent), so only the background refresh calls it.
type ModelFetchPort interface {
	Fetch(ctx context.Context, runtime models.AgentRuntime) (models.ModelListing, error)
}
