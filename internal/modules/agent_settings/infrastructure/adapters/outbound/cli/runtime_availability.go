package cli

import (
	"context"
	"os/exec"
	"sync"
	"time"

	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

const (
	installedProbeTimeout = 5 * time.Second
	// installedCacheTTL: probing starts a login shell per runtime and an executable rarely appears or
	// disappears, so the answer is reused far longer than a model listing.
	installedCacheTTL = 10 * time.Minute
)

var _ outbound.RuntimeAvailabilityPort = (*AgentCLIModelCatalogAdapter)(nil)

// installedEntry is the answer of a probe and when it was taken.
type installedEntry struct {
	checkedAt time.Time
	found     bool
}

// Installed reports whether the executable of runtime resolves in the login shell, the same
// environment that launches it. A runtime without a registered binary is not installed. The answer
// is reused for installedCacheTTL because every page render asks for it.
func (a *AgentCLIModelCatalogAdapter) Installed(ctx context.Context, runtime models.AgentRuntime) bool {
	bin, registered := a.bins[runtime]
	if !registered || bin == "" {
		return false
	}
	a.mu.Lock()
	entry, found := a.installed[runtime]
	a.mu.Unlock()
	if found && a.clock().Sub(entry.checkedAt) < installedCacheTTL {
		return entry.found
	}
	// Concurrent cold misses of one runtime share a single login shell. The probe is detached from
	// the first caller's cancellation so its answer still serves the callers that are waiting.
	answer, _, _ := a.probes.Do(string(runtime), func() (any, error) {
		resolved := a.probe(context.WithoutCancel(ctx), bin)
		a.mu.Lock()
		a.installed[runtime] = installedEntry{checkedAt: a.clock(), found: resolved}
		a.mu.Unlock()
		return resolved, nil
	})
	resolved, _ := answer.(bool)
	return resolved
}

// WarmInstalled probes every registered runtime concurrently so the first page render finds the
// cache filled instead of paying for a login shell. It returns when all probes have finished.
func (a *AgentCLIModelCatalogAdapter) WarmInstalled(ctx context.Context) {
	var group sync.WaitGroup
	for runtime := range a.bins {
		group.Add(1)
		go func() {
			defer group.Done()
			a.Installed(ctx, runtime)
		}()
	}
	group.Wait()
}

// probeInstalled asks the login shell whether bin resolves. A shell that cannot even start counts as not found.
func probeInstalled(ctx context.Context, bin string, vars []string) bool {
	boundedCtx, cancel := context.WithTimeout(ctx, installedProbeTimeout)
	defer cancel()
	flavor := nativeFlavor()
	invocation := loginShellInvocationFor(flavor, bin, nil, vars)
	invocation.Args = probeArgs(flavor, bin)
	command := exec.CommandContext(boundedCtx, invocation.Shell, invocation.Args...)
	command.Env = invocation.Env
	command.WaitDelay = time.Second
	return command.Run() == nil
}
