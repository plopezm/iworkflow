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
// error, so one slow or broken agent neither empties the catalog nor stops the others. A runtime found definitively
// missing loses its snapshot, so a restart does not list it again.
type RefreshModelCatalog struct {
	runtimes  *ListRuntimes
	fetcher   outbound.ModelFetchPort
	snapshots outbound.ModelSnapshotRepositoryPort
	settings  outbound.AgentSettingsRepositoryPort
	clock     func() time.Time
	logger    *slog.Logger
}

// NewRefreshModelCatalog builds the use case; clock gives the instant stored with each answer. settings tells the selected
// runtime, whose snapshot is kept even when it is missing: the bar shows it. logger reports the snapshots that could not be
// stored or deleted; nil uses the default logger.
func NewRefreshModelCatalog(
	runtimes *ListRuntimes,
	fetcher outbound.ModelFetchPort,
	snapshots outbound.ModelSnapshotRepositoryPort,
	settings outbound.AgentSettingsRepositoryPort,
	clock func() time.Time,
	logger *slog.Logger,
) *RefreshModelCatalog {
	if logger == nil {
		logger = slog.Default()
	}
	return &RefreshModelCatalog{runtimes: runtimes, fetcher: fetcher, snapshots: snapshots, settings: settings, clock: clock, logger: logger}
}

// Execute refreshes every installed runtime concurrently and returns when all of them finish or ctx ends. Then it deletes
// the snapshots of the runtimes that are definitively not installed.
func (u *RefreshModelCatalog) Execute(ctx context.Context) {
	installed := u.runtimes.Execute(ctx)
	var wg sync.WaitGroup
	for _, runtime := range installed {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u.ExecuteRuntime(ctx, runtime)
		}()
	}
	wg.Wait()
	u.forgetMissing(ctx, installed)
}

// forgetMissing deletes the snapshot of each runtime that is definitively not installed, so a restart does not list it
// again. Nothing is deleted when the context has ended (a cancelled probe says nothing), when the settings cannot be read
// (the selected runtime is unknown), or for the selected runtime, whose bar would stay pending with no way to refresh.
// An undetermined runtime and one with no answer keep their snapshot: "not installed" is only a lack of knowledge for them.
func (u *RefreshModelCatalog) forgetMissing(ctx context.Context, installed []models.AgentRuntime) {
	if ctx.Err() != nil {
		return
	}
	settings, err := u.settings.Get(ctx)
	if err != nil {
		u.logger.Warn("could not read the selected agent: the snapshots of the missing runtimes are kept", "error", err)
		return
	}
	present := make(map[models.AgentRuntime]bool, len(installed))
	for _, runtime := range installed {
		present[runtime] = true
	}
	for _, runtime := range models.AllRuntimes() {
		if present[runtime] || (settings.Runtime != nil && *settings.Runtime == runtime) || !u.runtimes.Missing(ctx, runtime) {
			continue
		}
		if deleteErr := u.snapshots.Delete(ctx, runtime); deleteErr != nil {
			u.logger.Warn("could not delete the model listing of a runtime that is not installed", "runtime", runtime, "error", deleteErr)
		}
	}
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
