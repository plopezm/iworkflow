package background_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/infrastructure/background"
)

// Spec model-catalog-snapshot S2: the models are refreshed once at start and then every interval, until ctx ends.

type countingRefresher struct{ runs atomic.Int64 }

func (c *countingRefresher) Execute(context.Context) { c.runs.Add(1) }

func TestRefreshLoopRefreshesAtOnceAndThenEveryInterval(t *testing.T) {
	refresher := &countingRefresher{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- background.RunRefreshLoop(ctx, refresher, 10*time.Millisecond) }()

	require.Eventually(t, func() bool { return refresher.runs.Load() >= 3 }, 2*time.Second, 5*time.Millisecond)
	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not stop when its context ended")
	}
}

func TestRefreshLoopRejectsANonPositiveInterval(t *testing.T) {
	err := background.RunRefreshLoop(context.Background(), &countingRefresher{}, 0)

	require.ErrorIs(t, err, background.ErrNonPositiveInterval)
}
