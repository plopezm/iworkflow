package application

import (
	"context"
	"sync"
	"time"

	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// RefreshModelCatalog asks the installed agents for their models and stores the answers. It is the only caller of
// the slow listing: the screens read the stored snapshots. A failed listing keeps the last good list and records the
// error, so one slow or broken agent neither empties the catalog nor stops the others.
type RefreshModelCatalog struct {
	runtimes  *ListRuntimes
	fetcher   outbound.ModelFetchPort
	snapshots outbound.ModelSnapshotRepositoryPort
	clock     func() time.Time
}

// NewRefreshModelCatalog builds the use case; clock gives the instant stored with each answer.
func NewRefreshModelCatalog(
	runtimes *ListRuntimes,
	fetcher outbound.ModelFetchPort,
	snapshots outbound.ModelSnapshotRepositoryPort,
	clock func() time.Time,
) *RefreshModelCatalog {
	return &RefreshModelCatalog{runtimes: runtimes, fetcher: fetcher, snapshots: snapshots, clock: clock}
}

// Execute refreshes every installed runtime concurrently and returns when all of them finish or ctx ends.
func (u *RefreshModelCatalog) Execute(ctx context.Context) {
	var wg sync.WaitGroup
	for _, runtime := range u.runtimes.Execute(ctx) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u.ExecuteRuntime(ctx, runtime)
		}()
	}
	wg.Wait()
}

// ExecuteRuntime refreshes one runtime. Storing the outcome cannot fail the caller: a screen has nothing to do about
// it, and the next refresh retries, so the error of a store that is itself broken is dropped here by design.
func (u *RefreshModelCatalog) ExecuteRuntime(ctx context.Context, runtime models.AgentRuntime) {
	listing, err := u.fetcher.Fetch(ctx, runtime)
	if err != nil {
		// A cancelled context says nothing about the agent: keep the snapshot as it is.
		if ctx.Err() != nil {
			return
		}
		_ = u.snapshots.SaveFailure(ctx, runtime, err.Error(), u.clock()) //nolint:errcheck // see the method comment
		return
	}
	_ = u.snapshots.SaveSuccess(ctx, runtime, listing.Bin, listing.Models, u.clock()) //nolint:errcheck // see the method comment
}
