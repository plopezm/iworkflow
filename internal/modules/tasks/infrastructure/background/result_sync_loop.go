package background

import (
	"context"
	"log/slog"
	"time"

	"iworkflow/internal/modules/tasks/domain/ports/inbound"
)

// ResultSyncTick is how often the node results still pending on the master are retried (30 seconds).
const ResultSyncTick = 30 * time.Second

// RunResultSyncLoop retries the pending node results until ctx ends, then returns nil. The first sweep runs at once.
// Each later sweep waits a full interval after the previous one finished, so a slow node delays the next sweep
// instead of queueing behind it. The composition root runs it in a goroutine it owns.
func RunResultSyncLoop(ctx context.Context, syncer inbound.PendingResultSyncer, interval time.Duration) error {
	if interval <= 0 {
		return ErrNonPositiveInterval
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		logResultSyncOutcome(syncer.Execute(ctx))
		timer.Reset(interval)
	}
}

func logResultSyncOutcome(synced int, err error) {
	if err != nil {
		slog.Warn("some node results are still pending", "error", err)
		return
	}
	if synced > 0 {
		slog.Info("node results synced to the master", "count", synced)
	}
}
