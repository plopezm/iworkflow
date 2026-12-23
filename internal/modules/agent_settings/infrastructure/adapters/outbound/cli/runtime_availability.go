package cli

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

const (
	installedProbeTimeout = 5 * time.Second
	// installedCacheTTL: probing starts a login shell per runtime and an executable rarely appears or
	// disappears, so a definitive answer (the shell ran and found it, or ran and did not) is reused far longer
	// than a model listing. A runtime installed later shows up on the next Rescan.
	installedCacheTTL = 10 * time.Minute
	// installedUnknownCacheTTL is how long an indeterminate probe (it timed out, was cancelled or the shell could
	// not start) is reused. It is two probe timeouts: long enough that a render does not pay a login shell for the
	// same failure again at once, short enough that a probe that failed under load does not hide an installed agent.
	installedUnknownCacheTTL = 2 * installedProbeTimeout
)

// probeResult is what a probe learned. Only a definitive result is cached for installedCacheTTL: a probe that could
// not run to the end says nothing about the executable.
type probeResult int

const (
	probeUnknown probeResult = iota // the probe did not finish: timeout, cancellation or a shell that did not start
	probeFound                      // the login shell resolved the executable
	probeMissing                    // the login shell ran and did not resolve it
)

var (
	_ outbound.RuntimeAvailabilityPort = (*AgentCLIModelCatalogAdapter)(nil)
	_ outbound.RuntimeRescanPort       = (*AgentCLIModelCatalogAdapter)(nil)
	_ outbound.RuntimeUndeterminedPort = (*AgentCLIModelCatalogAdapter)(nil)
)

// installedEntry is the answer of a probe and when it was taken.
type installedEntry struct {
	checkedAt time.Time
	result    probeResult
	// provisional marks a "found" carried over from an earlier definitive answer because the latest probe could
	// not finish. It is reused only for installedUnknownCacheTTL, so the probe is taken again soon.
	provisional bool
}

// ttl is how long the entry is reused: a definitive answer long, an indeterminate or provisional one briefly.
func (e installedEntry) ttl() time.Duration {
	if e.provisional {
		return installedUnknownCacheTTL
	}
	return installedTTL(e.result)
}

// Installed reports whether the executable of runtime resolves in the login shell, the same
// environment that launches it. A runtime without a registered binary is not installed. The answer
// is reused because every page render asks for it: a definitive one for installedCacheTTL, an indeterminate
// one for installedUnknownCacheTTL.
func (a *AgentCLIModelCatalogAdapter) Installed(ctx context.Context, runtime models.AgentRuntime) bool {
	bin, registered := a.bins[runtime]
	if !registered || bin == "" {
		return false
	}
	a.mu.Lock()
	entry, found := a.installed[runtime]
	generation := a.generation
	a.mu.Unlock()
	if found && a.clock().Sub(entry.checkedAt) < entry.ttl() {
		return entry.result == probeFound
	}
	// Concurrent cold misses of one runtime share a single login shell. The probe is detached from the
	// first caller's cancellation so its answer still serves the callers that are waiting and fills the cache;
	// it is bounded by installedProbeTimeout. A caller whose own context ends stops waiting and reports "not
	// installed" without caching that answer: the probe keeps running for the others.
	// The flight is keyed by the generation of the last Rescan, so a caller after a rescan never joins a probe that
	// began before it, and that older probe never writes its answer over a newer one.
	key := string(runtime) + "#" + strconv.FormatUint(generation, 10)
	flight := a.probes.DoChan(key, func() (any, error) {
		resolved := a.probe(context.WithoutCancel(ctx), bin)
		a.mu.Lock()
		if a.generation == generation {
			// A probe that did not finish (a slow or failing login shell, common on Windows) proves nothing, so the
			// last definitive answer stays in force, however many probes in a row fail, and the probe is taken
			// again soon. Only a definitive answer replaces it.
			next := installedEntry{checkedAt: a.clock(), result: resolved}
			if previous, had := a.installed[runtime]; resolved == probeUnknown && had && previous.result != probeUnknown {
				next.result, next.provisional = previous.result, true
			}
			a.installed[runtime] = next
			resolved = next.result
		}
		a.mu.Unlock()
		return resolved, nil
	})
	select {
	case <-ctx.Done():
		return false
	case result := <-flight:
		resolved, ok := result.Val.(probeResult)
		return result.Err == nil && ok && resolved == probeFound
	}
}

// Undetermined reports whether the last probe of a registered runtime could not finish and there is no earlier
// definitive answer to fall back on, so "not installed" is only a lack of knowledge.
func (a *AgentCLIModelCatalogAdapter) Undetermined(_ context.Context, runtime models.AgentRuntime) bool {
	if bin, registered := a.bins[runtime]; !registered || bin == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, found := a.installed[runtime]
	return found && entry.result == probeUnknown
}

// installedTTL is how long an answer is reused: a definitive one long, an indeterminate one briefly.
func installedTTL(result probeResult) time.Duration {
	if result == probeUnknown {
		return installedUnknownCacheTTL
	}
	return installedCacheTTL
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

// Rescan expires every cached answer and probes all runtimes again, so an agent installed (or removed) after the
// last probe shows up without waiting for the cache to expire. The expired answers are kept as the fallback of a
// probe that cannot finish: a failed rescan must not empty the list. It starts a new generation: a probe already in flight
// keeps running for the callers that were waiting on it, but it neither serves the callers after the rescan nor writes
// its answer into the cache, so a stale result cannot survive the rescan.
func (a *AgentCLIModelCatalogAdapter) Rescan(ctx context.Context) {
	a.mu.Lock()
	a.generation++
	for runtime, entry := range a.installed {
		entry.checkedAt = time.Time{}
		a.installed[runtime] = entry
	}
	a.mu.Unlock()
	a.WarmInstalled(ctx)
}

// probeInstalled asks the login shell whether bin resolves. Only a shell that ran to the end gives a definitive
// answer: one that cannot start, times out or is cancelled says nothing about bin, so the result is unknown.
func probeInstalled(ctx context.Context, bin string, vars []string) probeResult {
	boundedCtx, cancel := context.WithTimeout(ctx, installedProbeTimeout)
	defer cancel()
	flavor := nativeFlavor()
	invocation := loginShellInvocationFor(flavor, bin, nil, vars)
	invocation.Args = probeArgs(flavor, bin)
	command := exec.CommandContext(boundedCtx, invocation.Shell, invocation.Args...)
	command.Env = invocation.Env
	command.WaitDelay = time.Second
	return classifyProbe(command.Run(), boundedCtx.Err())
}

// Exit codes with which a login shell reports that `command -v` (or PowerShell's Get-Command check) did not resolve
// the program: 1 from bash, zsh, fish and the PowerShell script, 127 from shells that use "command not found".
const (
	exitNotResolved       = 1
	exitCommandNotFoundSh = 127
)

// classifyProbe turns the end of a probe into what it proved. Only those exit codes of a shell that ran to the end
// prove the program is missing. A shell killed by a signal (exit code -1, for example by the OOM killer), one that
// exits with another code (a failing rc file) and one that ended because its context did say nothing about the
// program, so they stay unknown and are probed again soon instead of hiding an installed agent for the whole TTL.
func classifyProbe(runErr error, ctxErr error) probeResult {
	if runErr == nil {
		return probeFound
	}
	var exit *exec.ExitError
	if ctxErr != nil || !errors.As(runErr, &exit) {
		return probeUnknown
	}
	if code := exit.ExitCode(); code == exitNotResolved || code == exitCommandNotFoundSh {
		return probeMissing
	}
	return probeUnknown
}
