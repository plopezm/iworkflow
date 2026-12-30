package cli

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// Rule: "missing" is a definitive answer only while it is current. A probe that ran to the end and did not find the
// executable says so for installedCacheTTL; an unconfigured executable, a remembered install and an unknown answer say
// nothing about the executable, so they are never missing.
func TestMissingIsOnlyACurrentDefinitiveAnswer(t *testing.T) {
	clock := &syncClock{now: time.Now()}
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi", models.RuntimeClaude: "claude"})
	adapter.clock = clock.Now
	var answer atomic.Int32
	answer.Store(int32(probeMissing))
	adapter.probe = func(context.Context, string) probeResult { return probeResult(answer.Load()) }
	ctx := context.Background()

	require.False(t, adapter.Missing(ctx, models.RuntimePi), "no answer yet")
	require.False(t, adapter.Installed(ctx, models.RuntimePi))
	require.True(t, adapter.Missing(ctx, models.RuntimePi), "the probe ran to the end and did not find it")
	require.False(t, adapter.Undetermined(ctx, models.RuntimePi), "missing is not undetermined")
	require.False(t, adapter.Missing(ctx, models.RuntimeClaude), "a runtime never probed is not missing")

	clock.Advance(installedCacheTTL + time.Second)
	require.False(t, adapter.Missing(ctx, models.RuntimePi), "an expired answer is not current")
}

func TestMissingIsFalseForAnUnconfiguredRuntimeAndForARememberedOne(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "", models.RuntimeClaude: "claude"})
	adapter.probe = func(context.Context, string) probeResult { return probeMissing }
	ctx := context.Background()

	require.False(t, adapter.Installed(ctx, models.RuntimePi))
	require.False(t, adapter.Missing(ctx, models.RuntimePi), "an unconfigured executable is not known to be missing")

	adapter.Remember(models.RuntimeClaude)
	require.False(t, adapter.Missing(ctx, models.RuntimeClaude), "a remembered install is not missing")
}

func TestMissingIsFalseWhenTheProbeWasCutShort(t *testing.T) {
	adapter := NewAgentCLIModelCatalogAdapter(map[models.AgentRuntime]string{models.RuntimePi: "pi"})
	adapter.probe = func(context.Context, string) probeResult { return probeUnknown }
	ctx := context.Background()

	require.False(t, adapter.Installed(ctx, models.RuntimePi))
	require.False(t, adapter.Missing(ctx, models.RuntimePi), "an unknown answer is not a missing executable")
	require.True(t, adapter.Undetermined(ctx, models.RuntimePi))
}
