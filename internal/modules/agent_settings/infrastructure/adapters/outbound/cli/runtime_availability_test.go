package cli

import (
	"context"
	"runtime"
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
	require.False(t, adapter.Installed(context.Background(), models.RuntimePi), "expired answer is probed again")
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
	adapter.probe = func(context.Context, string) bool {
		probes.Add(1)
		<-release
		return true
	}

	const callers = 8
	results := make(chan bool, callers)
	for i := 0; i < callers; i++ {
		go func() { results <- adapter.Installed(context.Background(), models.RuntimePi) }()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	for i := 0; i < callers; i++ {
		require.True(t, <-results)
	}

	require.EqualValues(t, 1, probes.Load(), "concurrent cold misses must not each spawn a login shell")
}

func TestWarmInstalledFillsTheCacheForEveryRegisteredRuntime(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
	var probes atomic.Int32
	adapter.probe = func(context.Context, string) bool { probes.Add(1); return true }

	adapter.WarmInstalled(context.Background())
	require.EqualValues(t, 2, probes.Load())
	require.True(t, adapter.Installed(context.Background(), models.RuntimePi))
	require.EqualValues(t, 2, probes.Load(), "warmed answers are served from the cache")
}
