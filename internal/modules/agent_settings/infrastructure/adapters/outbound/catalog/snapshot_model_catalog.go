// Package catalog serves the model lists from the stored snapshots, so the screens never wait for an agent.
package catalog

import (
	"context"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// SnapshotModelCatalog lists the models of a runtime from the snapshot the background refresh stored. It never runs
// an agent. A runtime whose list needs no process (Claude's aliases) is answered by the direct catalog instead.
type SnapshotModelCatalog struct {
	snapshots outbound.ModelSnapshotRepositoryPort
	bins      map[models.AgentRuntime]string
	direct    outbound.ModelCatalogPort
	directFor map[models.AgentRuntime]struct{}
}

var _ outbound.ModelCatalogPort = (*SnapshotModelCatalog)(nil)

// NewSnapshotModelCatalog builds the catalog. bins are the executables currently configured: a snapshot made by
// another executable is stale. direct answers the runtimes in directRuntimes without any snapshot.
func NewSnapshotModelCatalog(
	snapshots outbound.ModelSnapshotRepositoryPort,
	bins map[models.AgentRuntime]string,
	direct outbound.ModelCatalogPort,
	directRuntimes ...models.AgentRuntime,
) *SnapshotModelCatalog {
	copied := make(map[models.AgentRuntime]string, len(bins))
	for runtime, bin := range bins {
		copied[runtime] = bin
	}
	directFor := make(map[models.AgentRuntime]struct{}, len(directRuntimes))
	for _, runtime := range directRuntimes {
		directFor[runtime] = struct{}{}
	}
	return &SnapshotModelCatalog{snapshots: snapshots, bins: copied, direct: direct, directFor: directFor}
}

// List returns the stored models of runtime. A runtime without a registered executable has none. Before the first
// refresh, or when the stored list came from another executable, the answer is ErrCatalogPending. A failed refresh
// keeps the last good list; only a runtime that never listed successfully reports the failure.
func (c *SnapshotModelCatalog) List(ctx context.Context, runtime models.AgentRuntime) ([]models.ModelRef, error) {
	if _, direct := c.directFor[runtime]; direct {
		return c.direct.List(ctx, runtime) //nolint:wrapcheck // catalog errors are domain errors; passed unchanged
	}
	bin, registered := c.bins[runtime]
	if !registered {
		return make([]models.ModelRef, 0), nil
	}
	snapshot, found, err := c.snapshots.Find(ctx, runtime)
	if err != nil {
		return nil, err //nolint:wrapcheck // port errors are domain errors; passed unchanged
	}
	if found && snapshot.HasModels() && snapshot.Bin == bin {
		return append(make([]models.ModelRef, 0, len(snapshot.Models)), snapshot.Models...), nil
	}
	if found && !snapshot.HasModels() && snapshot.LastError != "" {
		return nil, agenterrors.StoredCatalog(snapshot.LastError) //nolint:wrapcheck // domain constructor returns a domain error
	}
	return nil, agenterrors.ErrCatalogPending
}
