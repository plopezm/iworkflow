package outbound

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// RuntimeReadinessPort tells whether listing the installed runtimes would have to wait for a probe.
type RuntimeReadinessPort interface {
	Ready(ctx context.Context) bool
}

// RuntimeMemoryPort records a runtime that was installed in an earlier session, before it is probed. The record is
// the last known answer until a probe confirms it, and it never replaces an answer that is already known.
type RuntimeMemoryPort interface {
	Remember(runtime models.AgentRuntime)
}
