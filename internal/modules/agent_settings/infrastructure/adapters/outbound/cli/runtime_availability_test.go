package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

func TestInstalledFindsTheBinaryInTheLoginShellAndRejectsAMissingOne(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX login shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{
		models.RuntimePi:          "sh",
		models.RuntimeGentleShell: "iwf-definitely-not-installed",
		models.RuntimeClaude:      "",
	})

	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.False(t, adapter.Installed(context.Background(), models.RuntimeGentleShell), "missing binary")
	require.False(t, adapter.Installed(context.Background(), models.RuntimeClaude), "empty binary")
	require.False(t, adapter.Installed(context.Background(), models.RuntimeCursor), "unregistered runtime")
}

func TestInstalledReusesTheAnswerUntilTheCacheExpires(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX login shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "sh"})
	adapter.clock = func() time.Time { return now }
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	adapter.bins[models.RuntimePi] = "iwf-definitely-not-installed"
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "fresh answer is reused")

	now = now.Add(installedCacheTTL + time.Second)
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "an expired answer is served at once")
	requireEventuallyInstalled(t, adapter, false)
}

func TestInstalledRetriesAnUnknownAnswerSoonerThanAMissingOne(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = func() time.Time { return now }
	var answer atomic.Int32
	answer.Store(int32(probeUnknown))
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		return probeResult(answer.Load())
	}

	require.False(t, adapter.Installed(context.Background(), models.RuntimePi), "an indeterminate probe is not installed")
	require.EqualValues(t, 1, probes.Load())

	// The probe could not finish: it must be taken again soon, and the executable now resolves.
	now = now.Add(installedUnknownCacheTTL + time.Second)
	answer.Store(int32(probeFound))
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi), "the last answer is served at once")
	requireEventuallyInstalled(t, adapter, true)
	require.EqualValues(t, 2, probes.Load(), "an unknown answer is probed again soon")
}

func TestInstalledKeepsAFoundAgentWhenALaterProbeCannotFinish(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = func() time.Time { return now }
	var answer atomic.Int32
	answer.Store(int32(probeFound))
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		return probeResult(answer.Load())
	}
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	// The definitive answer expires and the next probe times out: the agent stays installed.
	now = now.Add(installedCacheTTL + time.Second)
	answer.Store(int32(probeUnknown))
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "an unknown probe keeps the earlier found")
	requireCached(t, adapter, probeFound, true)
	require.EqualValues(t, 2, probes.Load())

	// The provisional answer is short-lived: it is probed again soon and a definitive missing wins.
	now = now.Add(installedUnknownCacheTTL + time.Second)
	answer.Store(int32(probeMissing))
	requireEventuallyInstalled(t, adapter, false) // a definitive missing replaces it
	require.EqualValues(t, 3, probes.Load())
}

// syncClock is a test clock that the background probes may read while the test moves it forward.
type syncClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *syncClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *syncClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestInstalledKeepsAFoundAgentHoweverLongProbesKeepFailing(t *testing.T) {
	clock := &syncClock{now: time.Now()}
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = clock.Now
	var answer atomic.Int32
	answer.Store(int32(probeFound))
	adapter.probe = func(context.Context, string) probeResult { return probeResult(answer.Load()) }
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	answer.Store(int32(probeUnknown))
	clock.Advance(installedCacheTTL + time.Second)
	for range 10 {
		require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "a failing probe keeps the last answer")
		clock.Advance(installedUnknownCacheTTL + time.Second)
	}
}

func TestARescanThatCannotFinishKeepsThePreviousAnswers(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	var answer atomic.Int32
	answer.Store(int32(probeFound))
	adapter.probe = func(context.Context, string) probeResult { return probeResult(answer.Load()) }
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	answer.Store(int32(probeUnknown))
	adapter.Rescan(context.Background())
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "a failed rescan keeps the list")

	answer.Store(int32(probeMissing))
	adapter.Rescan(context.Background())
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi), "a definitive missing still wins")
}

func TestInstalledKeepsAMissingAnswerForTheDefinitiveTTL(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = func() time.Time { return now }
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		return probeMissing
	}
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi))

	// Past the unknown TTL but not the definitive one: the missing answer is still reused, so no login shell runs.
	now = now.Add(installedUnknownCacheTTL + time.Second)
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.EqualValues(t, 1, probes.Load(), "a missing answer is reused until installedCacheTTL")

	now = now.Add(installedCacheTTL - installedUnknownCacheTTL - 2*time.Second)
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.EqualValues(t, 1, probes.Load(), "still reused just before installedCacheTTL")

	now = now.Add(2 * time.Second)
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.Eventually(t, func() bool { return probes.Load() == 2 }, 5*time.Second, time.Millisecond, "probed again once installedCacheTTL has passed")
}

func TestAProbeInFlightDuringRescanCannotOverwriteTheNewAnswer(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	var probes atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	adapter.probe = func(context.Context, string) probeResult {
		if probes.Add(1) == 1 {
			entered <- struct{}{}
			<-release
			return probeMissing
		}
		return probeFound
	}

	stale := make(chan bool, 1)
	go func() { stale <- adapter.Installed(context.Background(), models.RuntimePi) }()
	<-entered

	adapter.Rescan(context.Background())
	close(release)
	require.False(t, <-stale, "the caller that started before the rescan keeps its own answer")

	require.True(t, adapter.Installed(context.Background(), models.RuntimePi),
		"the probe that began before the rescan must not overwrite the post-rescan answer")
	require.EqualValues(t, 2, probes.Load())
}

func TestProbeInstalledClassifiesAShellThatRanToTheEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX login shell")
	}
	t.Setenv("SHELL", "/bin/sh")

	require.Equal(t, probeFound, probeInstalled(context.Background(), "sh", os.Environ()))
	require.Equal(t, probeMissing, probeInstalled(context.Background(), "iwf-definitely-not-installed", os.Environ()))

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	require.Equal(t, probeUnknown, probeInstalled(cancelled, "sh", os.Environ()), "a shell that never ran says nothing")
}

func TestListModelsOfAMissingBinaryIsEmptyNotAnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX login shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimeGentleShell: "iwf-definitely-not-installed"})

	result, err := adapter.List(context.Background(), models.RuntimeGentleShell)

	require.NoError(t, err)
	require.Empty(t, result)
}

func TestProbeArgsPerFlavor(t *testing.T) {
	require.Equal(t, []string{"-l", "-c", "command -v 'my pi'"}, probeArgs(flavorPOSIX, "my pi"))
	require.Equal(t, []string{"-NoLogo", "-NonInteractive", "-Command",
		"if (Get-Command 'pi' -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }"}, probeArgs(flavorPowerShell, "pi"))
}

func TestInstalledColdConcurrentCallsShareOneProbe(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	var probes atomic.Int32
	release := make(chan struct{})
	adapter.probe = func(context.Context, string) probeResult {
		probes.Add(1)
		<-release
		return probeFound
	}

	const callers = 8
	var entered atomic.Int32
	results := make(chan bool, callers)
	for i := 0; i < callers; i++ {
		go func() {
			entered.Add(1)
			results <- adapter.Installed(context.Background(), models.RuntimePi)
		}()
	}
	// Release the probe only once every caller has started, so they overlap it instead of reading the cache.
	require.Eventually(t, func() bool { return entered.Load() == callers && probes.Load() == 1 }, 5*time.Second, time.Millisecond)
	close(release)
	for i := 0; i < callers; i++ {
		require.True(t, <-results)
	}

	require.EqualValues(t, 1, probes.Load(), "concurrent cold misses must not each spawn a login shell")
}

func TestWarmInstalledFillsTheCacheForEveryRegisteredRuntime(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult { probes.Add(1); return probeFound }

	adapter.WarmInstalled(context.Background())
	require.EqualValues(t, 2, probes.Load())
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.EqualValues(t, 2, probes.Load(), "warmed answers are served from the cache")
}

func TestInstalledStopsWaitingWhenTheCallerContextEndsAndKeepsTheProbeForOthers(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	adapter.probe = func(context.Context, string) probeResult {
		started <- struct{}{}
		<-release
		return probeFound
	}
	ctx, cancel := context.WithCancel(context.Background())
	answer := make(chan bool, 1)
	go func() { answer <- adapter.Installed(ctx, models.RuntimePi) }()
	<-started

	cancel()

	require.False(t, <-answer, "a cancelled caller stops waiting for the probe")
	close(release)
	require.Eventually(t, func() bool { return adapter.Installed(context.Background(), models.RuntimePi) }, 5*time.Second, time.Millisecond,
		"the detached probe still fills the cache for later callers")
}

func TestRescanForgetsTheCachedAnswersAndProbesAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX login shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "sh"})
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))

	adapter.bins[models.RuntimePi] = "iwf-definitely-not-installed"
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi), "fresh answer is reused")

	adapter.Rescan(context.Background())

	require.False(t, adapter.Installed(context.Background(), models.RuntimePi), "the rescan probed again")
}

func TestClassifyProbeOnlyProvesMissingWhenTheShellReportsNotResolved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	run := func(script string) error { return exec.Command("/bin/sh", "-c", script).Run() }

	require.Equal(t, probeFound, classifyProbe(run("exit 0"), nil))
	require.Equal(t, probeMissing, classifyProbe(run("exit 1"), nil), "bash, zsh and fish report an unresolved program with 1")
	require.Equal(t, probeMissing, classifyProbe(run("exit 127"), nil), "command not found")
	require.Equal(t, probeUnknown, classifyProbe(run("exit 2"), nil), "an rc file that fails says nothing about the program")
	require.Equal(t, probeUnknown, classifyProbe(run("kill -9 $$"), nil), "a shell killed by a signal says nothing about the program")
	require.Equal(t, probeUnknown, classifyProbe(run("exit 1"), context.DeadlineExceeded), "a probe that ended with its context is unknown")
	require.Equal(t, probeUnknown, classifyProbe(errors.New("fork/exec: no such file"), nil), "a shell that did not start is unknown")
}

func TestUndeterminedOnlyWhenTheProbeCouldNotFinishAndNothingEarlierIsKnown(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
	var answer atomic.Int32
	answer.Store(int32(probeUnknown))
	adapter.probe = func(context.Context, string) probeResult { return probeResult(answer.Load()) }

	require.False(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.True(t, adapter.Undetermined(context.Background(), models.RuntimePi), "first probe failed: nothing known")
	require.False(t, adapter.Undetermined(context.Background(), models.RuntimeCursor), "unregistered runtime")

	answer.Store(int32(probeMissing))
	adapter.Rescan(context.Background())
	require.False(t, adapter.Undetermined(context.Background(), models.RuntimePi), "a definitive missing is knowledge")
}

func requireEventuallyInstalled(t *testing.T, adapter *AgentCLIModelCatalogAdapter, want bool) {
	t.Helper()
	require.Eventually(t, func() bool { return adapter.Installed(context.Background(), models.RuntimePi) == want },
		5*time.Second, time.Millisecond)
}

// requireCached waits for the background probe to store its answer.
func requireCached(t *testing.T, adapter *AgentCLIModelCatalogAdapter, result probeResult, provisional bool) {
	t.Helper()
	require.Eventually(t, func() bool {
		adapter.mu.Lock()
		defer adapter.mu.Unlock()
		entry := adapter.installed[models.RuntimePi]
		return entry.result == result && entry.provisional == provisional
	}, 5*time.Second, time.Millisecond)
}

func TestInstalledNeverWaitsOnceAnAnswerIsKnown(t *testing.T) {
	now := time.Now()
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.clock = func() time.Time { return now }
	release := make(chan struct{})
	defer close(release)
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) probeResult {
		if probes.Add(1) > 1 {
			<-release
		}
		return probeUnknown
	}
	require.False(t, adapter.Ready(context.Background()), "nothing known yet")
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.True(t, adapter.Ready(context.Background()))

	now = now.Add(installedUnknownCacheTTL + time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	require.False(t, adapter.Installed(ctx, models.RuntimePi))
	require.NoError(t, ctx.Err(), "a slow probe must not delay the caller")
}

func TestARememberedRuntimeIsInstalledWithoutWaitingUntilAProbeProvesItMissing(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	release := make(chan struct{})
	adapter.probe = func(context.Context, string) probeResult { <-release; return probeMissing }

	adapter.Remember(models.RuntimePi)

	require.True(t, adapter.Ready(context.Background()))
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	close(release)
	requireEventuallyInstalled(t, adapter, false)
}
