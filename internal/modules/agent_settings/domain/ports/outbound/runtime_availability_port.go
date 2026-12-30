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

// RuntimeUndeterminedPort tells that the answer about a runtime is unknown, because its probes could not finish and no
// definitive answer is known, so "not installed" is only a lack of knowledge. An availability adapter may implement it next to RuntimeAvailabilityPort.
type RuntimeUndeterminedPort interface {
	Undetermined(ctx context.Context, runtime models.AgentRuntime) bool
}
