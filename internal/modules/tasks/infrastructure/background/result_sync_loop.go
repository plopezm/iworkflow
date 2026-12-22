package background

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"iworkflow/internal/modules/tasks/domain/ports/inbound"
)

// ResultSyncTick is how often the node results still pending on the master are retried (30 seconds).
const ResultSyncTick = 30 * time.Second

// resultSyncLogInterval is how long a failure cause stays quiet after it was logged: a store that stays down is logged once
// per cause per interval, not on every pass.
const resultSyncLogInterval = 10 * time.Minute

// RunResultSyncLoop retries the pending node results until ctx ends, then returns nil. The first sweep runs at once.
// Each later sweep waits a full interval after the previous one finished, so a slow node delays the next sweep
// instead of queueing behind it. The composition root runs it in a goroutine it owns.
func RunResultSyncLoop(ctx context.Context, syncer inbound.PendingResultSyncer, interval time.Duration) error {
	if interval <= 0 {
		return ErrNonPositiveInterval
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	reporter := newResultSyncReporter(resultSyncLogInterval, time.Now)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		synced, err := syncer.Execute(ctx)
		logResultSyncOutcome(reporter, synced, err)
		timer.Reset(interval)
	}
}

// resultSyncReporter decides which failures of the sweep are logged: each distinct cause (one line of the joined error) once
// per interval. The loop is its only user, so it is not safe for concurrent use.
type resultSyncReporter struct {
	interval time.Duration
	now      func() time.Time
	logged   map[string]time.Time
}

func newResultSyncReporter(interval time.Duration, now func() time.Time) *resultSyncReporter {
	return &resultSyncReporter{interval: interval, now: now, logged: map[string]time.Time{}}
}

// causesToLog returns the causes of err that are due now, and records them as logged. A cause logged less than one interval
// ago is not returned again. Causes older than the interval are forgotten, so the memory stays bounded by one interval.
func (r *resultSyncReporter) causesToLog(err error) []string {
	if err == nil {
		return nil
	}
	now := r.now()
	for cause, at := range r.logged {
		if now.Sub(at) >= r.interval {
			delete(r.logged, cause)
		}
	}
	var due []string
	for _, cause := range strings.Split(err.Error(), "\n") {
		if cause == "" {
			continue
		}
		if _, seen := r.logged[cause]; seen {
			continue
		}
		r.logged[cause] = now
		due = append(due, cause)
	}
	return due
}

// recovered forgets every logged cause. A pass that completes without error ended the failures, so a cause that comes back is
// logged again at once, not after the interval.
func (r *resultSyncReporter) recovered() {
	clear(r.logged)
}

func logResultSyncOutcome(reporter *resultSyncReporter, synced int, err error) {
	for _, cause := range reporter.causesToLog(err) {
		slog.Warn("some node results are still pending", "error", cause)
	}
	if err != nil {
		return
	}
	reporter.recovered()
	if synced > 0 {
		slog.Info("node results synced to the master", "count", synced)
	}
}
