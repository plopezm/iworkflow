package application

import (
	"context"
	"log/slog"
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
	logger    *slog.Logger
}

// NewRefreshModelCatalog builds the use case; clock gives the instant stored with each answer. logger reports the
// snapshots that could not be stored; nil uses the default logger.
func NewRefreshModelCatalog(
	runtimes *ListRuntimes,
	fetcher outbound.ModelFetchPort,
	snapshots outbound.ModelSnapshotRepositoryPort,
	clock func() time.Time,
	logger *slog.Logger,
) *RefreshModelCatalog {
	if logger == nil {
		logger = slog.Default()
	}
	return &RefreshModelCatalog{runtimes: runtimes, fetcher: fetcher, snapshots: snapshots, clock: clock, logger: logger}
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
// it and the next refresh retries. A store that cannot save is logged, so a stale catalog leaves a trace.
func (u *RefreshModelCatalog) ExecuteRuntime(ctx context.Context, runtime models.AgentRuntime) {
	listing, err := u.fetcher.Fetch(ctx, runtime)
	if err != nil {
		// A cancelled context says nothing about the agent: keep the snapshot as it is.
		if ctx.Err() != nil {
			return
		}
		if saveErr := u.snapshots.SaveFailure(ctx, runtime, err.Error(), u.clock()); saveErr != nil {
			u.logger.Warn("could not store the failed model listing", "runtime", runtime, "listing_error", err, "error", saveErr)
		}
		return
	}
	if saveErr := u.snapshots.SaveSuccess(ctx, runtime, listing.Bin, listing.Models, u.clock()); saveErr != nil {
		u.logger.Warn("could not store the model listing", "runtime", runtime, "error", saveErr)
	}
}
