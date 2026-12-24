package guard

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultTimeout bounds a run that does not set Timeout.
const DefaultTimeout time.Duration = 60 * time.Second

// MaxTimeout is the longest Timeout a run may request.
const MaxTimeout time.Duration = 10 * time.Minute

// MaxStdinBytes is the largest Stdin a run may deliver. A larger input is refused before anything runs.
const MaxStdinBytes int = 64 << 10

// DefaultMaxOutputBytes caps stdout and, separately, stderr when a run does not set MaxOutputBytes.
const DefaultMaxOutputBytes int = 64 << 10

// sandboxProbeTTL is how long a probe result holds. A sandbox that stops working, or one that appears, is noticed
// after this long instead of at the next restart.
const sandboxProbeTTL time.Duration = 10 * time.Minute

// sandboxRetryTTL is how long a result of "no sandbox" holds, shorter so a transient probe failure heals soon.
const sandboxRetryTTL time.Duration = time.Minute

// MaxOutputCeiling is the largest MaxOutputBytes a run may ask for, so one command cannot make the host buffer without bound.
const MaxOutputCeiling int = 16 << 20

// shellPath runs Command. It is fixed, so the host's SHELL never decides how a command is read.
const shellPath string = "/bin/sh"

// Spec describes one command to run for an actor.
type Spec struct {
	// Actor is the bot that asks to run the command. Root must be the root assigned to this actor.
	Actor string
	// Root is the directory the command runs in. It is resolved with symbolic links and must be the actor's root.
	Root string
	// Command runs through /bin/sh -c. Set exactly one of Command and Argv.
	Command string
	// Argv runs without a shell; Argv[0] must be absolute. Set exactly one of Command and Argv.
	Argv []string
	// Timeout ends the run and kills its whole process group. Zero means DefaultTimeout; more than MaxTimeout is refused.
	Timeout time.Duration
	// MaxOutputBytes caps stdout and stderr, each. Zero means DefaultMaxOutputBytes.
	MaxOutputBytes int
	// Stdin is the input the command reads on its standard input, at most MaxStdinBytes. It is delivered on the pipe
	// only: never in argv, never in the environment, never in an audit event, and never part of the authorized target,
	// so a grant covers the command line whatever input it is given. Empty means the command reads /dev/null.
	Stdin []byte
	// AllowNetwork keeps the network reachable inside a sandbox. Without a sandbox the process has the host's network
	// and only the grant decides whether it runs at all.
	AllowNetwork bool
}

// Result is what one run produced. A non-zero ExitCode, a timeout and truncated output are reported here, not as errors.
type Result struct {
	// ExitCode is the process exit status, or -1 when the process was killed by a signal.
	ExitCode int
	Stdout   string
	Stderr   string
	// Truncated reports that stdout or stderr was longer than the cap and the excess was discarded.
	Truncated bool
	// TimedOut reports that the run was killed when its timeout expired.
	TimedOut bool
	// Sandboxed reports that an operating-system sandbox confined the process.
	Sandboxed bool
}

// ExecConfig holds the dependencies of an Executor. Guard, Auditor, Clock and IDs are required. Sandboxes are tried in
// order; the first one whose self-test passes confines every run. With none available, every command needs a grant.
type ExecConfig struct {
	Guard     *Guard
	Auditor   Auditor
	Clock     Clock
	IDs       IDGenerator
	Sandboxes []Sandbox
	// Extra lists the assigned directories outside the actor's root (see ExtraRoot). Optional. A sandboxed command mounts
	// them, read-only or writable as assigned; without a sandbox they are not mounted and a command still needs a grant.
	Extra ExtraRootLookup
}

// Executor runs commands for actors. It holds only the cached sandbox decision, guarded by a mutex, and is safe for
// concurrent use when its dependencies are.
type Executor struct {
	guard   *Guard
	auditor Auditor
	clock   Clock
	ids     IDGenerator

	candidates []Sandbox
	extra      ExtraRootLookup

	mu      sync.Mutex
	probed  bool
	probeAt time.Time
	// refreshing is true while one caller re-probes; the others keep the cached sandbox.
	refreshing bool
	sandbox    Sandbox
}

// NewExecutor builds an Executor. It fails with ErrInvalidConfig when a required dependency or a sandbox is nil.
func NewExecutor(cfg ExecConfig) (*Executor, error) {
	if cfg.Guard == nil || cfg.Auditor == nil || cfg.Clock == nil || cfg.IDs == nil {
		return nil, fmt.Errorf("%w: executor needs a guard, an auditor, a clock and an id generator", ErrInvalidConfig)
	}
	for i, candidate := range cfg.Sandboxes {
		if candidate == nil {
			return nil, fmt.Errorf("%w: sandbox %d is nil", ErrInvalidConfig, i)
		}
	}
	return &Executor{
		guard:      cfg.Guard,
		auditor:    cfg.Auditor,
		clock:      cfg.Clock,
		ids:        cfg.IDs,
		candidates: slices.Clone(cfg.Sandboxes),
		extra:      cfg.Extra,
	}, nil
}

// plan is a validated spec ready to run.
type plan struct {
	root      string
	argv      []string
	target    string
	timeout   time.Duration
	maxOutput int
	stdin     []byte
}

// Run executes spec and returns what it produced. When an operating-system sandbox is available, the command runs
// confined without asking. Otherwise it runs only when guard authorizes the exact command line (action exec), and an
// authorization failure is returned unchanged: *PermissionRequiredError, ErrDenied, or another guard error.
//
// A command that was granted without a sandbox is not confined at all: it has the user's files and network, and a
// process it detaches into a new session with setsid outlives the timeout kill. Only the sandbox contains that.
//
// Every run is audited twice: run_started before the process exists (if that record fails, the command does not run)
// and run_finished afterwards. Run returns an error when the command cannot start or the spec is invalid. A non-zero
// exit, a timeout or truncated output are reported in Result with a nil error.
func (e *Executor) Run(ctx context.Context, spec Spec) (Result, error) {
	p, err := e.plan(ctx, spec)
	if err != nil {
		return Result{}, err
	}
	sb, err := e.sandboxFor(ctx, spec.Actor)
	if err != nil {
		return Result{}, err
	}
	sandboxed := isolating(sb)
	if !sandboxed {
		if err := e.guard.Authorize(ctx, Request{Actor: spec.Actor, Action: ActionExec, Target: p.target}); err != nil {
			return Result{}, err
		}
	}
	argv := p.argv
	if sandboxed {
		if spec.AllowNetwork {
			// A sandbox cuts the network off; opening it is a decision of the user, asked per command.
			if err := e.guard.Authorize(ctx, Request{Actor: spec.Actor, Action: ActionNet, Target: p.target}); err != nil {
				return Result{}, err
			}
		}
		mounts, err := e.mounts(ctx, spec.Actor)
		if err != nil {
			return Result{}, err
		}
		argv, err = sb.Wrap(Confinement{Root: p.root, AllowNetwork: spec.AllowNetwork, Extra: mounts}, p.argv)
		if err != nil {
			return Result{}, fmt.Errorf("wrap command in sandbox %s: %w", sb.Name(), err)
		}
	}
	runID := e.ids.NewID()
	if runID == "" {
		return Result{}, fmt.Errorf("%w: generated run id is empty", ErrInvalidRequest)
	}

	started := e.clock.Now()
	base := Event{Actor: spec.Actor, Action: ActionExec, Target: p.target, RunID: runID, Sandboxed: sandboxed}
	startEvent := base
	startEvent.Time = started
	startEvent.Outcome = OutcomeRunStarted
	if err := e.auditor.Record(ctx, startEvent); err != nil {
		return Result{}, fmt.Errorf("record run start, command not run: %w", err)
	}

	res, runErr := runProcess(ctx, argv, p.root, p.timeout, p.maxOutput, p.stdin)
	res.Sandboxed = sandboxed

	finished := e.clock.Now()
	endEvent := base
	endEvent.Time = finished
	endEvent.Outcome = OutcomeRunFinished
	endEvent.ExitCode = res.ExitCode
	endEvent.Duration = finished.Sub(started)
	endEvent.TimedOut = res.TimedOut
	if runErr != nil {
		endEvent.Outcome = OutcomeError
		endEvent.Err = runErr
	}
	// The end record is written even when ctx was cancelled, so the audit log shows how the run ended.
	auditCtx, cancelAudit := afterTheFact(ctx)
	defer cancelAudit()
	if auditErr := e.auditor.Record(auditCtx, endEvent); auditErr != nil {
		return res, errors.Join(runErr, fmt.Errorf("record run end: %w", auditErr))
	}
	return res, runErr
}

// plan validates spec and resolves its root. The root must be the actor's assigned root, judged by its real location.
func (e *Executor) plan(ctx context.Context, spec Spec) (plan, error) {
	if strings.TrimSpace(spec.Actor) == "" {
		return plan{}, fmt.Errorf("%w: actor is empty", ErrInvalidRequest)
	}
	root, err := Confine(spec.Root, spec.Root)
	if err != nil {
		return plan{}, fmt.Errorf("run root: %w", err)
	}
	assigned, err := e.guard.roots(ctx, spec.Actor)
	if err != nil {
		return plan{}, fmt.Errorf("look up root of %s: %w", spec.Actor, err)
	}
	realAssigned, err := Confine(assigned, assigned)
	if err != nil {
		return plan{}, fmt.Errorf("assigned root of %s: %w", spec.Actor, err)
	}
	if realAssigned != root {
		return plan{}, fmt.Errorf("%w: run root %s is not the root of %s", ErrOutsideRoot, root, spec.Actor)
	}
	argv, target, err := commandLine(spec)
	if err != nil {
		return plan{}, err
	}
	timeout, err := resolveTimeout(spec.Timeout)
	if err != nil {
		return plan{}, err
	}
	maxOutput, err := resolveMaxOutput(spec.MaxOutputBytes)
	if err != nil {
		return plan{}, err
	}
	if len(spec.Stdin) > MaxStdinBytes {
		return plan{}, fmt.Errorf("%w: stdin is %d bytes, more than the %d allowed", ErrInvalidRequest, len(spec.Stdin), MaxStdinBytes)
	}
	return plan{root: root, argv: argv, target: target, timeout: timeout, maxOutput: maxOutput, stdin: spec.Stdin}, nil
}

// commandLine returns the argv to execute and the exact target the guard authorizes. A Command is matched as typed.
// An Argv is matched as "argv:" followed by each argument quoted with strconv.Quote, joined by single spaces.
func commandLine(spec Spec) ([]string, string, error) {
	hasCommand := spec.Command != ""
	hasArgv := len(spec.Argv) > 0
	if hasCommand == hasArgv {
		return nil, "", fmt.Errorf("%w: set exactly one of command and argv", ErrInvalidRequest)
	}
	if hasCommand {
		if strings.TrimSpace(spec.Command) == "" || strings.ContainsRune(spec.Command, 0) {
			return nil, "", fmt.Errorf("%w: command is blank or contains a NUL byte", ErrInvalidRequest)
		}
		return []string{shellPath, "-c", spec.Command}, spec.Command, nil
	}
	if !filepath.IsAbs(spec.Argv[0]) {
		return nil, "", fmt.Errorf("%w: argv[0] must be an absolute path", ErrInvalidRequest)
	}
	quoted := make([]string, 0, len(spec.Argv))
	for _, arg := range spec.Argv {
		if strings.ContainsRune(arg, 0) {
			return nil, "", fmt.Errorf("%w: argument contains a NUL byte", ErrInvalidRequest)
		}
		quoted = append(quoted, strconv.Quote(arg))
	}
	// The prefix keeps a grant for an argv from covering the same text typed as a shell command, where the shell
	// would expand it.
	return slices.Clone(spec.Argv), "argv:" + strings.Join(quoted, " "), nil
}

func resolveTimeout(d time.Duration) (time.Duration, error) {
	switch {
	case d == 0:
		return DefaultTimeout, nil
	case d < 0 || d > MaxTimeout:
		return 0, fmt.Errorf("%w: timeout must be above zero and at most %s", ErrInvalidRequest, MaxTimeout)
	}
	return d, nil
}

func resolveMaxOutput(n int) (int, error) {
	switch {
	case n == 0:
		return DefaultMaxOutputBytes, nil
	case n < 0:
		return 0, fmt.Errorf("%w: max output bytes must not be negative", ErrInvalidRequest)
	case n > MaxOutputCeiling:
		return 0, fmt.Errorf("%w: max output bytes must be at most %d", ErrInvalidRequest, MaxOutputCeiling)
	}
	return n, nil
}

// sandboxFor returns the sandbox that confines runs, or None. The candidates are probed again once the cached result
// is older than its TTL; the outcome is recorded in the audit log only when it changes. If that record fails, the
// outcome is not cached, so the next run probes again. A probe failure is not an error: it means no sandbox, so
// commands need grants.
//
// The first probe runs under the lock, so no command starts before a sandbox is known. A refresh does not: while one
// caller re-probes, the others keep the cached sandbox, so a hung sandbox binary cannot block every run. A result of
// None is trusted for a shorter time, so a transient probe failure does not strip confinement for the whole TTL.
func (e *Executor) sandboxFor(ctx context.Context, actor string) (Sandbox, error) {
	e.mu.Lock()
	if !e.probed {
		defer e.mu.Unlock()
		return e.detect(ctx, actor)
	}
	if e.clock.Now().Sub(e.probeAt) < e.cacheTTL() || e.refreshing {
		cached := e.sandbox
		e.mu.Unlock()
		return cached, nil
	}
	e.refreshing = true
	e.mu.Unlock()

	// A panic in a sandbox must not leave refreshing set, or no later run would ever probe again.
	probed := false
	defer func() {
		if !probed {
			e.mu.Lock()
			e.refreshing = false
			e.mu.Unlock()
		}
	}()
	chosen, failures := e.probe(ctx)
	probed = true

	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshing = false
	return e.commit(ctx, actor, chosen, failures)
}

// cacheTTL is how long the cached result holds. The caller holds the lock.
func (e *Executor) cacheTTL() time.Duration {
	if isolating(e.sandbox) {
		return sandboxProbeTTL
	}
	return sandboxRetryTTL
}

// detect probes and caches the result. The caller holds the lock.
func (e *Executor) detect(ctx context.Context, actor string) (Sandbox, error) {
	chosen, failures := e.probe(ctx)
	return e.commit(ctx, actor, chosen, failures)
}

// probe self-tests the candidates in order and returns the first that passes, or None with every failure.
func (e *Executor) probe(ctx context.Context) (Sandbox, []error) {
	probeCtx := context.WithoutCancel(ctx)
	var failures []error
	for _, candidate := range e.candidates {
		if err := selfTest(probeCtx, candidate); err != nil {
			failures = append(failures, err)
			continue
		}
		return candidate, failures
	}
	return None{}, failures
}

// commit records a changed outcome and caches chosen. The caller holds the lock.
func (e *Executor) commit(ctx context.Context, actor string, chosen Sandbox, failures []error) (Sandbox, error) {
	if e.probed && e.sandbox.Name() == chosen.Name() {
		// Nothing changed since the last probe: refresh the clock without another audit record.
		e.probeAt = e.clock.Now()
		return chosen, nil
	}
	outcome := OutcomeSandboxReady
	if !isolating(chosen) {
		outcome = OutcomeSandboxUnavailable
	}
	event := Event{
		Time:    e.clock.Now(),
		Actor:   actor,
		Action:  ActionExec,
		Target:  "sandbox:" + chosen.Name(),
		Outcome: outcome,
		Err:     errors.Join(failures...),
	}
	if err := e.auditor.Record(ctx, event); err != nil {
		return nil, fmt.Errorf("record sandbox detection: %w", err)
	}
	e.sandbox = chosen
	e.probed = true
	e.probeAt = e.clock.Now()
	return chosen, nil
}

// isolating reports whether sb confines processes. None does not.
func isolating(sb Sandbox) bool {
	_, none := sb.(None)
	return !none
}
