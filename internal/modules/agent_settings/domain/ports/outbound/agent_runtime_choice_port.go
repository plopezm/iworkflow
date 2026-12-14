package outbound

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// AgentRuntimeChoicePort stores the agent the user picked for the first time. The check and the write are one atomic
// step: two first answers at the same moment keep one of them, and a stored choice is never overwritten.
type AgentRuntimeChoicePort interface {
	// ChooseRuntimeIfUnset stores the runtime when no agent is stored yet and reports whether it did. The other
	// settings are left as they are.
	ChooseRuntimeIfUnset(ctx context.Context, runtime models.AgentRuntime) (bool, error)
}
