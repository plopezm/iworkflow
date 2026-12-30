package cli

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// Rule: the background re-probe is owned by the adapter. Close cancels it and returns only once it has returned.
func TestCloseCancelsTheBackgroundProbeAndWaitsForIt(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = func() time.Time { return now }
	var probes atomic.Int32
	started := make(chan struct{}, 1)
	var returned atomic.Bool
	adapter.probe = func(ctx context.Context, _ string) probeResult {
		if probes.Add(1) == 1 {
			return probeFound
		}
		started <- struct{}{}
		<-ctx.Done()
		returned.Store(true)
		return probeUnknown
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	now = now.Add(installedCacheTTL + time.Second)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "the expired answer is served at once")
	<-started

	adapter.Close()

	require.True(t, returned.Load(), "Close cancels the background probe and waits for it to return")
}

// Rule: waiters are not cancelled with the first caller. The probe belongs to the adapter, so a caller that stops
// waiting leaves the probe running for the callers that still wait on it.
func TestAWaiterKeepsTheProbeWhenTheFirstCallerCancels(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	var probes atomic.Int32
	adapter.probe = func(ctx context.Context, _ string) probeResult {
		probes.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
			return probeFound
		case <-ctx.Done():
			return probeUnknown
		}
	}
	first, cancelFirst := context.WithCancel(context.Background())
	firstAnswer := make(chan bool, 1)
	go func() { firstAnswer <- adapter.Installed(first, models.RuntimePi) }()
	<-entered

	secondAnswer := make(chan bool, 1)
	go func() { secondAnswer <- adapter.Installed(context.Background(), models.RuntimePi) }()
	cancelFirst()
	require.False(t, <-firstAnswer, "the cancelled caller stops waiting")

	close(release)
	require.True(t, <-secondAnswer, "the other caller still gets the answer of the shared probe")
	require.EqualValues(t, 1, probes.Load(), "the callers share one probe")
	adapter.Close()
}

// Rule: a probe cut short by Close does not overwrite a good answer. The earlier found answer stays in the cache as it
// was, not as a provisional entry.
func TestAProbeCutShortByCloseDoesNotOverwriteAGoodAnswer(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = func() time.Time { return now }
	var probes atomic.Int32
	started := make(chan struct{}, 1)
	adapter.probe = func(ctx context.Context, _ string) probeResult {
		if probes.Add(1) == 1 {
			return probeFound
		}
		started <- struct{}{}
		<-ctx.Done()
		return probeUnknown
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	now = now.Add(installedCacheTTL + time.Second)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	<-started

	adapter.Close()

	adapter.mu.Lock()
	entry := adapter.installed[models.RuntimePi]
	adapter.mu.Unlock()
	require.Equal(t, probeFound, entry.result, "the cut-short probe keeps the good answer")
	require.False(t, entry.provisional, "the answer is not demoted to a provisional one")
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "a closed adapter still answers from its cache")
}

// Rule: a caller that read the cache before an answer was stored, and starts its probe after, takes the stored answer:
// no second login shell runs for a runtime that is already known. The window between the read and the probe is forced here.
func TestAColdCallerTakesAnAnswerStoredAfterItLookedAtTheCache(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		return probeFound
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	flight := adapter.startProbe(context.Background(), models.RuntimePi, "pi", adapter.generation, false)

	require.Equal(t, probeFound, flight.result, "the caller takes the stored answer")
	require.EqualValues(t, 1, probes.Load(), "no probe starts for a runtime whose answer is already stored")
}

// Rule: a Rescan after Close discards no answer from the cache. The answer it expires is still served, with no probe.
func TestARescanAfterCloseKeepsServingTheCachedAnswer(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		return probeFound
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	adapter.Close()
	adapter.Rescan(context.Background())

	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "the answer discarded by the rescan is still served after Close")
	require.EqualValues(t, 1, probes.Load(), "no probe starts once the adapter is closed")
}

// Rule: no probe starts after Close, while Installed keeps answering from the cache.
func TestNoProbeStartsAfterClose(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
	adapter.clock = func() time.Time { return now }
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		return probeFound
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.EqualValues(t, 1, probes.Load())

	adapter.Close()
	adapter.Close() // idempotent

	now = now.Add(installedCacheTTL + time.Second)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "the cached answer is served without a probe")
	require.False(t, adapter.Installed(context.Background(), models.RuntimeClaude), "a runtime never probed gets no probe after Close")
	adapter.WarmInstalled(context.Background())
	adapter.Rescan(context.Background())
	require.EqualValues(t, 1, probes.Load(), "no probe starts once the adapter is closed")
}

// Rule: Close may race with callers that start probes. Each probe is either started before Close and waited for, or not
// started at all; none leaks or panics.
func TestCloseRacesWithProbeStartsWithoutLeaking(t *testing.T) {
	for range 50 {
		adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
		adapter.probe = func(context.Context, string) probeResult { return probeMissing }
		var callers sync.WaitGroup
		for range 8 {
			callers.Add(1)
			go func() {
				defer callers.Done()
				adapter.Installed(context.Background(), models.RuntimePi)
				adapter.Rescan(context.Background())
			}()
		}
		adapter.Close()
		callers.Wait()
	}
}
