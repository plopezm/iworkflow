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
	// installedNegativeCacheTTL: a "not found" may be a probe that timed out under load, so it is retried soon
	// instead of hiding an installed agent for the whole installedCacheTTL.
	installedNegativeCacheTTL = 10 * time.Second
)

var (
	_ outbound.RuntimeAvailabilityPort = (*AgentCLIModelCatalogAdapter)(nil)
	_ outbound.RuntimeRescanPort       = (*AgentCLIModelCatalogAdapter)(nil)
)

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
	if found && a.clock().Sub(entry.checkedAt) < installedTTL(entry.found) {
		return entry.found
	}
	// Concurrent cold misses of one runtime share a single login shell. The probe is detached from the
	// first caller's cancellation so its answer still serves the callers that are waiting and fills the cache;
	// it is bounded by installedProbeTimeout. A caller whose own context ends stops waiting and reports "not
	// installed" without caching that answer: the probe keeps running for the others.
	flight := a.probes.DoChan(string(runtime), func() (any, error) {
		resolved := a.probe(context.WithoutCancel(ctx), bin)
		a.mu.Lock()
		a.installed[runtime] = installedEntry{checkedAt: a.clock(), found: resolved}
		a.mu.Unlock()
		return resolved, nil
	})
	select {
	case <-ctx.Done():
		return false
	case result := <-flight:
		resolved, ok := result.Val.(bool)
		return result.Err == nil && ok && resolved
	}
}

// installedTTL is how long an answer is reused: a positive one long, a negative one briefly.
func installedTTL(found bool) time.Duration {
	if found {
		return installedCacheTTL
	}
	return installedNegativeCacheTTL
}

// WarmInstalled probes every registered runtime concurrently so the first page render finds the
// cache filled instead of paying for a login shell. It returns when all probes have finished or ctx ends;
// a probe still running then finishes on its own, bounded by installedProbeTimeout.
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

// Rescan forgets every cached answer and probes all runtimes again, so an agent installed (or removed) after the
// last probe shows up without waiting for the cache to expire. A probe already in flight is not dropped: it shares
// its answer with the callers that wait for it and refills the cache.
func (a *AgentCLIModelCatalogAdapter) Rescan(ctx context.Context) {
	a.mu.Lock()
	a.installed = make(map[models.AgentRuntime]installedEntry)
	a.mu.Unlock()
	a.WarmInstalled(ctx)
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
