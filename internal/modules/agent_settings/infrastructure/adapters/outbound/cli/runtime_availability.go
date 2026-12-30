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
	// installedProbeTimeout bounds a probe that a caller waits for: a cold answer, or one a Rescan discarded.
	installedProbeTimeout = 5 * time.Second
	// installedBackgroundProbeTimeout bounds a re-probe that nobody waits for, so a slow login shell may take longer
	// without delaying any screen.
	installedBackgroundProbeTimeout = 30 * time.Second
	// installedCacheTTL: probing starts a login shell per runtime and an executable rarely appears or
	// disappears, so a definitive answer (the shell ran and found it, or ran and did not) is reused far longer
	// than a model listing. A runtime installed later shows up on the next Rescan.
	installedCacheTTL = 10 * time.Minute
	// installedUnknownCacheTTL is how long an indeterminate probe (it timed out, was cancelled or the shell could
	// not start) is reused. It is two probe timeouts: long enough that a render does not pay a login shell for the
	// same failure again at once, short enough that a probe that failed under load does not hide an installed agent.
	installedUnknownCacheTTL = 2 * installedProbeTimeout
	// rememberedInconclusiveLimit is how many inconclusive probes in a row keep a remembered install listed. The
	// third one gives up on it: the runtime is then undetermined, not listed.
	rememberedInconclusiveLimit = 3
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
	_ outbound.RuntimeMissingPort      = (*AgentCLIModelCatalogAdapter)(nil)
	_ outbound.RuntimeReadinessPort    = (*AgentCLIModelCatalogAdapter)(nil)
	_ outbound.RuntimeMemoryPort       = (*AgentCLIModelCatalogAdapter)(nil)
)

// installedEntry is the answer of a probe and when it was taken.
type installedEntry struct {
	checkedAt time.Time
	result    probeResult
	// provisional marks a "found" carried over from an earlier answer because the latest probe could not finish.
	// It is reused only for installedUnknownCacheTTL, so the probe is taken again soon.
	provisional bool
	// remembered marks an answer seeded from an earlier session that no probe has confirmed yet. A definitive probe
	// replaces it with a confirmed entry.
	remembered bool
	// inconclusive counts the inconclusive probes since the answer was remembered.
	inconclusive int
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
// one for installedUnknownCacheTTL. An expired answer is still returned at once while the probe runs again in the
// background; only a runtime with no answer (or one a Rescan discarded) makes the caller wait.
func (a *AgentCLIModelCatalogAdapter) Installed(ctx context.Context, runtime models.AgentRuntime) bool {
	bin, registered := a.bins[runtime]
	if !registered || bin == "" {
		return false
	}
	a.mu.Lock()
	entry, found := a.installed[runtime]
	generation := a.generation
	a.mu.Unlock()
	if found && !entry.checkedAt.IsZero() {
		if a.clock().Sub(entry.checkedAt) >= entry.ttl() {
			a.startProbe(ctx, runtime, bin, generation, true)
		}
		return entry.result == probeFound
	}
	flight := a.startProbe(ctx, runtime, bin, generation, false)
	if flight == nil {
		// The adapter is closed: no probe starts. An answer a Rescan expired is still served from the cache.
		return found && entry.result == probeFound
	}
	select {
	case <-ctx.Done():
		return false
	case <-flight.done:
		return flight.result == probeFound
	}
}

// probeFlight is one probe in flight. Its result is set before done closes, so a waiter reads it only after done.
// cancel ends the probe; cutByClose records that Close ended it, so its unknown answer says nothing about the executable.
type probeFlight struct {
	done       chan struct{}
	result     probeResult
	cancel     context.CancelFunc
	cutByClose bool
}

// startProbe runs the probe of runtime unless one of the same kind and generation is already in flight, and returns the
// flight a caller can wait on. It returns nil once the adapter is closed: no probe starts after Close. A background
// probe (nobody waits) is bounded by installedBackgroundProbeTimeout; a probe a caller waits for by
// installedProbeTimeout. The two kinds never share a flight, so a waiting caller never joins a 30 s background probe.
// The flight belongs to the adapter, not to its first caller: its context keeps the values of the caller's but not its
// cancellation, so a caller that stops waiting does not cancel it for the others. Close cancels and waits for every flight.
// The flight is keyed by the generation of the last Rescan, so a caller after a rescan never joins a probe that
// began before it, and that older probe never writes its answer over a newer one.
func (a *AgentCLIModelCatalogAdapter) startProbe(ctx context.Context, runtime models.AgentRuntime, bin string, generation uint64, background bool) *probeFlight {
	timeout, kind := installedProbeTimeout, "wait"
	if background {
		timeout, kind = installedBackgroundProbeTimeout, "background"
	}
	key := string(runtime) + "#" + kind + "#" + strconv.FormatUint(generation, 10)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	// The caller read the cache before this lock, and an answer may have been stored since: a current one is taken, so no
	// probe runs for a runtime that is already known.
	if entry, found := a.installed[runtime]; found && !entry.checkedAt.IsZero() && a.clock().Sub(entry.checkedAt) < entry.ttl() {
		return settledFlight(entry.result)
	}
	if flight, running := a.flights[key]; running {
		return flight
	}
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	flight := &probeFlight{done: make(chan struct{}), cancel: cancel}
	a.flights[key] = flight
	// The Add is made under the lock that Close sets closed with, so no Add races the Wait of Close.
	a.probesDone.Add(1)
	go a.runProbe(key, flight, probeCtx, runtime, bin, generation)
	return flight
}

// settledFlight is a flight that has already finished with result: a caller takes the answer without a probe.
func settledFlight(result probeResult) *probeFlight {
	done := make(chan struct{})
	close(done)
	return &probeFlight{done: done, result: result}
}

// runProbe runs one flight to its end and stores its answer. A probe that Close cut short says nothing about the
// executable, so it leaves the cache as it was; a probe of a superseded generation writes nothing either.
func (a *AgentCLIModelCatalogAdapter) runProbe(key string, flight *probeFlight, probeCtx context.Context, runtime models.AgentRuntime, bin string, generation uint64) {
	defer a.probesDone.Done()
	defer flight.cancel()
	resolved := a.probe(probeCtx, bin)
	a.mu.Lock()
	defer a.mu.Unlock()
	cutShort := resolved == probeUnknown && flight.cutByClose
	if a.generation == generation && !cutShort {
		previous, had := a.installed[runtime]
		next := settle(previous, had, resolved, a.clock())
		a.installed[runtime] = next
		resolved = next.result
	}
	delete(a.flights, key)
	flight.result = resolved
	close(flight.done)
}

// Close stops the adapter for shutdown. No probe starts afterwards; the probes in flight are cancelled and Close returns
// once every one of them has returned. The answers already held stay readable, so Installed keeps serving the cache.
// Close is safe to call more than once.
func (a *AgentCLIModelCatalogAdapter) Close() {
	a.mu.Lock()
	a.closed = true
	for _, flight := range a.flights {
		flight.cutByClose = true
		flight.cancel()
	}
	a.mu.Unlock()
	a.probesDone.Wait()
}

// settle returns the entry that a finished probe leaves for a runtime. A definitive answer replaces everything and
// confirms the runtime. A probe that did not finish proves nothing, so it falls back on the previous answer: an
// earlier confirmed one stays in force, however many probes in a row fail, and is probed again soon; a remembered
// one is handled by rememberedFallback.
func settle(previous installedEntry, had bool, resolved probeResult, now time.Time) installedEntry {
	if resolved != probeUnknown {
		return installedEntry{checkedAt: now, result: resolved}
	}
	switch {
	case !had:
		return installedEntry{checkedAt: now, result: probeUnknown}
	case previous.remembered:
		return rememberedFallback(previous, now)
	case previous.result != probeUnknown:
		return installedEntry{checkedAt: now, result: previous.result, provisional: true}
	default:
		return installedEntry{checkedAt: now, result: probeUnknown}
	}
}

// rememberedFallback is the entry an inconclusive probe leaves over a remembered install. It is kept for the first
// rememberedInconclusiveLimit-1 inconclusive probes, then becomes unknown. The flag stays until a definitive probe.
func rememberedFallback(previous installedEntry, now time.Time) installedEntry {
	next := installedEntry{checkedAt: now, result: previous.result, remembered: true, inconclusive: previous.inconclusive}
	if previous.result != probeFound {
		return next // already given up on: it stays unknown
	}
	next.inconclusive++
	if next.inconclusive < rememberedInconclusiveLimit {
		next.provisional = true
		return next
	}
	next.result = probeUnknown
	return next
}

// Remember takes a runtime as installed in an earlier session, as the last known answer. It is already expired,
// so the next caller probes it again without waiting, and it stays unconfirmed until a probe settles it. It never
// overrides an answer that is already known.
func (a *AgentCLIModelCatalogAdapter) Remember(runtime models.AgentRuntime) {
	if bin := a.bins[runtime]; bin == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, found := a.installed[runtime]; !found {
		a.installed[runtime] = installedEntry{checkedAt: time.Unix(0, 0), result: probeFound, remembered: true}
	}
}

// Ready reports whether Installed answers every registered runtime without waiting for a probe.
func (a *AgentCLIModelCatalogAdapter) Ready(_ context.Context) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for runtime, bin := range a.bins {
		if entry, found := a.installed[runtime]; bin != "" && (!found || entry.checkedAt.IsZero()) {
			return false
		}
	}
	return true
}

// Undetermined reports whether the last answer of a registered runtime is unknown: its probes could not finish and
// there is no definitive answer, confirmed or remembered, to fall back on. Then "not installed" is only a lack of
// knowledge.
func (a *AgentCLIModelCatalogAdapter) Undetermined(_ context.Context, runtime models.AgentRuntime) bool {
	if bin, registered := a.bins[runtime]; !registered || bin == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, found := a.installed[runtime]
	return found && entry.result == probeUnknown
}

// Missing reports whether runtime is definitively not installed: its answer is a probe that ran to the end and did not
// find the executable, and it is still current. An unconfigured runtime, a remembered install, an unknown answer and an
// expired answer say nothing about the executable, so they are not missing.
func (a *AgentCLIModelCatalogAdapter) Missing(_ context.Context, runtime models.AgentRuntime) bool {
	if bin, registered := a.bins[runtime]; !registered || bin == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, found := a.installed[runtime]
	return found && !entry.checkedAt.IsZero() && entry.result == probeMissing && a.clock().Sub(entry.checkedAt) < entry.ttl()
}

// installedTTL is how long an answer is reused: a definitive one long, an indeterminate one briefly.
func installedTTL(result probeResult) time.Duration {
	if result == probeUnknown {
		return installedUnknownCacheTTL
	}
	return installedCacheTTL
}

// WarmInstalled probes every registered runtime concurrently so the first page render finds the
// cache filled instead of paying for a login shell. It returns when the runtimes with no answer (or one a Rescan
// discarded) have been probed, or ctx ends. A remembered or expired answer is returned at once and refreshed in the
// background, where the probe runs for at most installedBackgroundProbeTimeout.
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
// its answer into the cache, so a stale result cannot survive the rescan. The rescan waits for its own probes, which
// are bounded by installedProbeTimeout, never for a background probe of the previous generation.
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
	boundedCtx, cancel := boundProbe(ctx)
	defer cancel()
	flavor := nativeFlavor()
	invocation := loginShellInvocationFor(flavor, bin, nil, vars)
	invocation.Args = probeArgs(flavor, bin)
	command := exec.CommandContext(boundedCtx, invocation.Shell, invocation.Args...)
	command.Env = invocation.Env
	command.WaitDelay = time.Second
	return classifyProbe(command.Run(), boundedCtx.Err())
}

// boundProbe keeps the deadline of a probe's context when it has one: the background probes carry their own longer
// budget. A context without a deadline gets installedProbeTimeout.
func boundProbe(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, bounded := ctx.Deadline(); bounded {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, installedProbeTimeout)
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
