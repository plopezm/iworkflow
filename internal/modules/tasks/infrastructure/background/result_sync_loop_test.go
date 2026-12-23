package background_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/infrastructure/background"
)

// syncerFake counts the sweeps of the result sync loop; each sweep reports on called, without blocking the loop.
type syncerFake struct {
	mu     sync.Mutex
	calls  int
	called chan struct{}
	err    error
}

func newSyncerFake(err error) *syncerFake {
	return &syncerFake{called: make(chan struct{}, 1000), err: err}
}

func (s *syncerFake) Execute(context.Context) (int, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	select {
	case s.called <- struct{}{}:
	default:
	}
	return 0, s.err
}

func (s *syncerFake) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// The loop sweeps at once, then again after each interval, and returns nil when its context ends.
func TestResultSyncLoopSweepsAtOnceThenEveryInterval(t *testing.T) {
	syncer := newSyncerFake(nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- background.RunResultSyncLoop(ctx, syncer, 10*time.Millisecond) }()

	<-syncer.called
	<-syncer.called
	cancel()
	require.NoError(t, <-done)
	assert.GreaterOrEqual(t, syncer.count(), 2)
}

// A failing sweep is logged and the loop goes on at the next tick.
func TestResultSyncLoopKeepsGoingAfterAFailedSweep(t *testing.T) {
	syncer := newSyncerFake(errors.New("el nodo no contesta"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- background.RunResultSyncLoop(ctx, syncer, 10*time.Millisecond) }()

	<-syncer.called
	<-syncer.called
	cancel()
	require.NoError(t, <-done)
}

// A non-positive interval is refused before any sweep runs.
func TestResultSyncLoopRefusesANonPositiveInterval(t *testing.T) {
	syncer := newSyncerFake(nil)

	err := background.RunResultSyncLoop(context.Background(), syncer, 0)

	assert.ErrorIs(t, err, background.ErrNonPositiveInterval)
	assert.Zero(t, syncer.count())
}

// The default tick is bounded: a sweep runs at most every 30 seconds.
func TestResultSyncTickIsBounded(t *testing.T) {
	assert.Equal(t, 30*time.Second, background.ResultSyncTick)
}
