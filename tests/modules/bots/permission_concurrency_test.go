package bots_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// permissionIDs hands out unique identifiers from many goroutines.
type permissionIDs struct{ n atomic.Int64 }

func (p *permissionIDs) NewID() string { return fmt.Sprintf("perm%d", p.n.Add(1)) }

// concurrencyNow is the time of the stores in these tests.
var concurrencyNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// The screens and the bots decide permissions at the same time. Each request and each decision is one transaction, and
// it must queue behind the others rather than fail: a deferred transaction that reads and then writes fails at once with
// SQLITE_BUSY when another writer committed in between, and the busy timeout does not retry that.
func TestConcurrentRequestsAndDecisionsNeverFailBusy(t *testing.T) {
	store, err := persistence.NewPermissionStore(dbtest.New(t), screenClock{at: concurrencyNow}, &permissionIDs{})
	require.NoError(t, err)
	ctx := context.Background()

	const workers = 48
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: fmt.Sprintf("/outside/file-%d.txt", i)}
			id, err := store.RequestPermission(ctx, req)
			if err != nil {
				errs <- fmt.Errorf("request %d: %w", i, err)
				return
			}
			if _, err := store.Resolve(ctx, id, guard.DecisionAllowAlways, "user"); err != nil {
				errs <- fmt.Errorf("decide %d: %w", i, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	var failures []error
	for err := range errs {
		failures = append(failures, err)
	}
	assert.Empty(t, failures, "every request and decision succeeds, with no SQLITE_BUSY")

	grants, err := store.ListGrants(ctx, 100)
	require.NoError(t, err)
	assert.Len(t, grants, workers-len(failures), "every decided request left its grant")
}

// Two users deciding the same request at once: exactly one decision is recorded, and the other is refused as already
// decided, not as a database failure.
func TestConcurrentDecisionsOfOneRequestDecideItOnce(t *testing.T) {
	store, err := persistence.NewPermissionStore(dbtest.New(t), screenClock{at: concurrencyNow}, &permissionIDs{})
	require.NoError(t, err)
	ctx := context.Background()
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionEdit, Target: "/outside/a.txt"})
	require.NoError(t, err)

	const deciders = 16
	var wg sync.WaitGroup
	var decided, alreadyDecided, other atomic.Int64
	for range deciders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.Resolve(ctx, id, guard.DecisionAllowOnce, "user")
			switch {
			case err == nil:
				decided.Add(1)
			case errors.Is(err, guard.ErrAlreadyDecided):
				alreadyDecided.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int64(1), decided.Load())
	assert.Equal(t, int64(deciders-1), alreadyDecided.Load())
	assert.Zero(t, other.Load(), "no decision fails with a database error")
}
