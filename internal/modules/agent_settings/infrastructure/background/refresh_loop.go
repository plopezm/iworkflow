// Package background holds the long-running loops of the agent settings module. The composition root runs each one
// in a goroutine it owns and waits for it on shutdown.
package background

import (
	"context"
	"errors"
	"time"
)

// RefreshTick is how often the model snapshots are refreshed. The listing starts the agent process, so it is not
// run more often; the screens read the stored snapshot and a manual refresh covers the impatient case.
const RefreshTick = 5 * time.Minute

// ErrNonPositiveInterval reports a loop interval that is zero or negative.
var ErrNonPositiveInterval = errors.New("el intervalo del bucle debe ser positivo")

// ModelRefresher refreshes the stored model lists of the installed agents.
type ModelRefresher interface {
	Execute(ctx context.Context)
}

// RunRefreshLoop refreshes the model snapshots at once, so a restarted server has them before the first screen asks,
// and then a full interval after each refresh finished, until ctx ends. It then returns nil.
func RunRefreshLoop(ctx context.Context, refresher ModelRefresher, interval time.Duration) error {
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
		refresher.Execute(ctx)
		timer.Reset(interval)
	}
}
