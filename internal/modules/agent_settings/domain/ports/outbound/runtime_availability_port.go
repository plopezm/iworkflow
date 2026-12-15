package outbound

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// RuntimeAvailabilityPort tells whether the executable of a runtime exists on this machine.
type RuntimeAvailabilityPort interface {
	Installed(ctx context.Context, runtime models.AgentRuntime) bool
}

// RuntimeRescanPort forgets what is known about the installed runtimes and probes them again.
type RuntimeRescanPort interface {
	Rescan(ctx context.Context)
}
