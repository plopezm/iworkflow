package application

import (
	"context"
	"log/slog"

	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// RestoreRuntimes remembers which runtimes were installed in the last session, so the screens after a restart do not
// wait for the probes.
type RestoreRuntimes struct {
	snapshots outbound.ModelSnapshotRepositoryPort
	memory    outbound.RuntimeMemoryPort
}

// NewRestoreRuntimes builds the use case.
func NewRestoreRuntimes(snapshots outbound.ModelSnapshotRepositoryPort, memory outbound.RuntimeMemoryPort) *RestoreRuntimes {
	return &RestoreRuntimes{snapshots: snapshots, memory: memory}
}

// Execute remembers as installed every runtime with a snapshot. One without a snapshot, or whose snapshot cannot be
// read, is left to its probe: a missing snapshot does not show that the executable is absent.
func (u *RestoreRuntimes) Execute(ctx context.Context) {
	for _, runtime := range models.AllRuntimes() {
		_, found, err := u.snapshots.Find(ctx, runtime)
		if err != nil {
			slog.WarnContext(ctx, "could not restore the installed runtime", "runtime", runtime, "error", err)
			continue
		}
		if found {
			u.memory.Remember(runtime)
		}
	}
}
