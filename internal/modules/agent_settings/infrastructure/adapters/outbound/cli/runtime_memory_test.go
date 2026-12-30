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

// checkedAtOf reads when the answer of pi was last stored.
func checkedAtOf(adapter *AgentCLIModelCatalogAdapter) time.Time {
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	return adapter.installed[models.RuntimePi].checkedAt
}

// reprobe moves the clock past every cache TTL and re-probes pi in the background until a probe stores a new answer,
// which it returns. A caller can join a flight whose answer is already stored but not yet forgotten; such a caller
// runs no probe, so the caller asks again.
func reprobe(t *testing.T, adapter *AgentCLIModelCatalogAdapter, clock *syncClock) installedEntry {
	t.Helper()
	before := checkedAtOf(adapter)
	clock.Advance(installedCacheTTL + time.Second)
	var entry installedEntry
	require.Eventually(t, func() bool {
		adapter.Installed(context.Background(), models.RuntimePi)
		adapter.mu.Lock()
		defer adapter.mu.Unlock()
		entry = adapter.installed[models.RuntimePi]
		return !entry.checkedAt.Equal(before)
	}, 5*time.Second, 5*time.Millisecond, "the background probe never stored its answer")
	return entry
}

// awaitFirstAnswer waits until the probe that the first call on a remembered runtime started has stored its answer. That
// probe is the first one of the test, so the clock may move only after its answer: otherwise it could store the answer
// after the next probe has read the clock. The Remember seed is stamped at the Unix epoch, so any other stamp is a stored answer.
func awaitFirstAnswer(t *testing.T, adapter *AgentCLIModelCatalogAdapter) installedEntry {
	t.Helper()
	var entry installedEntry
	require.Eventually(t, func() bool {
		adapter.mu.Lock()
		defer adapter.mu.Unlock()
		entry = adapter.installed[models.RuntimePi]
		return !entry.checkedAt.Equal(time.Unix(0, 0))
	}, 5*time.Second, 5*time.Millisecond, "the first background probe never stored its answer")
	return entry
}

// untilDeadline is how long ctx has left, or -1 when it has no deadline.
func untilDeadline(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return -1
	}
	return time.Until(deadline)
}

func receiveBudget(t *testing.T, budgets <-chan time.Duration) time.Duration {
	t.Helper()
	select {
	case budget := <-budgets:
		return budget
	case <-time.After(5 * time.Second):
		t.Fatal("no probe ran")
		return 0
	}
}

func TestRememberSeedsAnUnconfirmedAnswerThatNeverOverridesAnExistingOne(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
	adapter.clock = func() time.Time { return now }
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult { probes.Add(1); return probeMissing }

	adapter.Remember(models.RuntimePi)
	adapter.Remember(models.RuntimeClaude)
	require.True(t, adapter.Ready(context.Background()), "a remembered runtime needs no probe to answer")
	require.False(t, adapter.Undetermined(context.Background(), models.RuntimePi), "remembered is not undetermined")

	adapter.mu.Lock()
	seeded := adapter.installed[models.RuntimePi]
	adapter.mu.Unlock()
	require.True(t, seeded.remembered)
	require.Equal(t, probeFound, seeded.result)
	require.True(t, now.Sub(seeded.checkedAt) >= seeded.ttl(), "a remembered answer is expired, so it is probed again")

	// A remembered answer never overrides one a probe confirmed: the fresh confirmed answer stays, with no new probe.
	var confirmations atomic.Int32
	fresh := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	fresh.clock = func() time.Time { return now }
	fresh.probe = func(context.Context, string) probeResult { confirmations.Add(1); return probeMissing }
	require.False(t, fresh.Installed(context.Background(), models.RuntimePi))
	fresh.Remember(models.RuntimePi)
	require.False(t, fresh.Installed(context.Background(), models.RuntimePi), "the confirmed missing answer stays")
	require.False(t, fresh.Undetermined(context.Background(), models.RuntimePi))
	require.EqualValues(t, 1, confirmations.Load(), "no probe ran for the remembered answer")
}

func TestARememberedInstalledSurvivesTwoInconclusiveProbesThenBecomesUndetermined(t *testing.T) {
	clock := &syncClock{now: time.Now()}
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = clock.Now
	adapter.probe = func(context.Context, string) probeResult { return probeUnknown }
	adapter.Remember(models.RuntimePi)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "a remembered answer is served at once")
	// The first call started the first inconclusive probe in the background: the test waits for its answer before it moves on.
	entry := awaitFirstAnswer(t, adapter)
	require.Equal(t, 1, entry.inconclusive)
	require.Equal(t, probeFound, entry.result, "the first two inconclusive probes keep the remembered install")
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.False(t, adapter.Undetermined(context.Background(), models.RuntimePi))

	entry = reprobe(t, adapter, clock)
	require.Equal(t, 2, entry.inconclusive)
	require.Equal(t, probeFound, entry.result, "the first two inconclusive probes keep the remembered install")
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.False(t, adapter.Undetermined(context.Background(), models.RuntimePi))

	entry = reprobe(t, adapter, clock)
	require.Equal(t, 3, entry.inconclusive)
	require.Equal(t, probeUnknown, entry.result, "the third inconclusive probe makes it unknown")
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi), "an unknown runtime is not listed")
	require.True(t, adapter.Undetermined(context.Background(), models.RuntimePi))
}

func TestADefinitiveAnswerClearsTheRememberedFlag(t *testing.T) {
	clock := &syncClock{now: time.Now()}
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = clock.Now
	var answer atomic.Int32
	answer.Store(int32(probeUnknown))
	adapter.probe = func(context.Context, string) probeResult { return probeResult(answer.Load()) }
	adapter.Remember(models.RuntimePi)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	// The first call started the first inconclusive probe in the background: the test waits for its answer before it moves on.
	entry := awaitFirstAnswer(t, adapter)
	require.Equal(t, 1, entry.inconclusive)

	answer.Store(int32(probeFound))
	entry = reprobe(t, adapter, clock)
	require.False(t, entry.remembered, "a definitive answer confirms the runtime")
	require.Equal(t, probeFound, entry.result)
	require.Equal(t, 0, entry.inconclusive)

	// Confirmed now: however many inconclusive probes follow, the install is kept, as for any probed runtime.
	answer.Store(int32(probeUnknown))
	for range 6 {
		entry = reprobe(t, adapter, clock)
		require.Equal(t, probeFound, entry.result)
		require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
		require.False(t, adapter.Undetermined(context.Background(), models.RuntimePi))
	}
}

func TestProbeDeadlinesAreFiveSecondsWhenBlockingAndThirtyWhenInTheBackground(t *testing.T) {
	clock := &syncClock{now: time.Now()}
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = clock.Now
	budgets := make(chan time.Duration, 8)
	adapter.probe = func(ctx context.Context, _ string) probeResult {
		budgets <- untilDeadline(ctx)
		return probeFound
	}

	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "a cold answer is awaited")
	blocking := receiveBudget(t, budgets)
	require.Greater(t, blocking, 4*time.Second)
	require.LessOrEqual(t, blocking, installedProbeTimeout, "a caller waits for a probe bounded at 5 s")

	clock.Advance(installedCacheTTL + time.Second)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	background := receiveBudget(t, budgets)
	require.Greater(t, background, installedBackgroundProbeTimeout-time.Second)
	require.LessOrEqual(t, background, installedBackgroundProbeTimeout, "a re-probe nobody waits for is bounded at 30 s")

	adapter.Rescan(context.Background())
	rescan := receiveBudget(t, budgets)
	require.Greater(t, rescan, 4*time.Second)
	require.LessOrEqual(t, rescan, installedProbeTimeout, "a rescan waits for a probe bounded at 5 s")
}

func TestBoundProbeAppliesTheDefaultOnlyWithoutACallerDeadline(t *testing.T) {
	bounded, cancel := boundProbe(context.Background())
	defer cancel()
	require.Greater(t, untilDeadline(bounded), 4*time.Second)
	require.LessOrEqual(t, untilDeadline(bounded), installedProbeTimeout)

	caller, cancelCaller := context.WithTimeout(context.Background(), installedBackgroundProbeTimeout)
	defer cancelCaller()
	kept, cancelKept := boundProbe(caller)
	defer cancelKept()
	want, _ := caller.Deadline()
	got, ok := kept.Deadline()
	require.True(t, ok)
	require.Equal(t, want, got, "a caller deadline is kept, not replaced by the default")
}

func TestRescanDoesNotWaitForABackgroundProbe(t *testing.T) {
	clock := &syncClock{now: time.Now()}
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = clock.Now
	release := make(chan struct{})
	defer close(release)
	started := make(chan struct{}, 1)
	var calls atomic.Int32
	var once sync.Once
	adapter.probe = func(ctx context.Context, _ string) probeResult {
		if calls.Add(1) == 1 {
			return probeFound // the cold answer, awaited by the caller
		}
		if budget := untilDeadline(ctx); budget > 0 && budget <= installedProbeTimeout {
			return probeFound // a blocking probe
		}
		once.Do(func() { started <- struct{}{} })
		select {
		case <-release:
		case <-ctx.Done():
		}
		return probeFound
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	clock.Advance(installedCacheTTL + time.Second)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	<-started

	done := make(chan struct{})
	go func() {
		adapter.Rescan(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the rescan waited for a background probe that is bounded at 30 s")
	}
}
