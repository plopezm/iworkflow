package guard_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/require"
)

// execFixture is the guard fixture with an executor built on it.
type execFixture struct {
	fixture
	exec *guard.Executor
}

func newExecFixture(t *testing.T, sandboxes ...guard.Sandbox) execFixture {
	t.Helper()
	fx := newFixture(t)
	return execFixture{fixture: fx, exec: buildExecutor(t, fx.g, fx.audit, sandboxes...)}
}

func buildExecutor(t *testing.T, g *guard.Guard, auditor guard.Auditor, sandboxes ...guard.Sandbox) *guard.Executor {
	t.Helper()
	ex, err := guard.NewExecutor(guard.ExecConfig{
		Guard:     g,
		Auditor:   auditor,
		Clock:     fixedClock{},
		IDs:       &seqIDs{},
		Sandboxes: sandboxes,
	})
	require.NoError(t, err)
	return ex
}

// command returns a spec for bot1 that runs command in its root.
func command(fx fixture, command string) guard.Spec {
	return guard.Spec{Actor: "bot1", Root: fx.root, Command: command}
}

// allowFromRun runs spec once, which must ask the user, and answers the request with decision.
func allowFromRun(t *testing.T, fx execFixture, spec guard.Spec, decision guard.Decision) {
	t.Helper()
	_, err := fx.exec.Run(context.Background(), spec)
	id := pendingIDOf(t, err)
	require.NoError(t, fx.g.Resolve(context.Background(), id, decision, "pablo"))
}

// runEvents returns the audit events with the given outcome, in order.
func runEvents(audit *guard.MemoryAuditor, outcome guard.Outcome) []guard.Event {
	var out []guard.Event
	for _, e := range audit.Events() {
		if e.Outcome == outcome {
			out = append(out, e)
		}
	}
	return out
}

// auditFailsOn is an auditor that refuses one outcome and records everything else.
type auditFailsOn struct {
	inner   guard.Auditor
	outcome guard.Outcome
}

func (a auditFailsOn) Record(ctx context.Context, event guard.Event) error {
	if event.Outcome == a.outcome {
		return errors.New("disk full")
	}
	return a.inner.Record(ctx, event)
}

// fakeSandbox is a sandbox whose Wrap is chosen by the test. It records every confinement it is asked for.
type fakeSandbox struct {
	name string
	wrap func(calls int32, conf guard.Confinement, argv []string) ([]string, error)
	mu   sync.Mutex
	conf []guard.Confinement
	n    atomic.Int32
}

func (f *fakeSandbox) Name() string {
	return f.name
}

func (f *fakeSandbox) Wrap(conf guard.Confinement, argv []string) ([]string, error) {
	f.mu.Lock()
	f.conf = append(f.conf, conf)
	f.mu.Unlock()
	return f.wrap(f.n.Add(1), conf, argv)
}

func (f *fakeSandbox) confinements() []guard.Confinement {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]guard.Confinement(nil), f.conf...)
}

// identitySandbox passes commands through unchanged, as a sandbox that confines nothing would.
func identitySandbox() *fakeSandbox {
	return &fakeSandbox{name: "identity", wrap: func(_ int32, _ guard.Confinement, argv []string) ([]string, error) {
		return argv, nil
	}}
}

// heartbeatCommand starts a background loop that appends to hb every 50 ms, then runs tail as the foreground command.
func heartbeatCommand(hb, tail string) string {
	return fmt.Sprintf("(while :; do echo x >> %s; sleep 0.05; done) & %s", hb, tail)
}

// assertNoSurvivor checks that the heartbeat file has stopped growing: no process left by the run still writes to it.
func assertNoSurvivor(t *testing.T, hb string) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	first := fileSize(t, hb)
	time.Sleep(400 * time.Millisecond)
	require.Positive(t, first, "the background loop must have written before the run ended")
	require.Equal(t, first, fileSize(t, hb), "a process left behind by the run is still writing")
}

func fileSize(t *testing.T, p string) int64 {
	t.Helper()
	info, err := os.Stat(p)
	require.NoError(t, err)
	return info.Size()
}

func TestRunWithoutSandboxNeverExecutesWithoutAGrant(t *testing.T) {
	fx := newExecFixture(t)
	marker := filepath.Join(fx.root, "marker")
	spec := command(fx.fixture, "touch "+marker)

	_, err := fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrPermissionRequired)
	require.NoFileExists(t, marker, "a command without a grant must not run")

	id := pendingIDOf(t, err)
	require.NoError(t, fx.g.Resolve(context.Background(), id, guard.DecisionDeny, "pablo"))
	_, err = fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrDenied)
	require.NotErrorIs(t, err, guard.ErrPermissionRequired)
	require.NoFileExists(t, marker, "a denied command must never run")
}

func TestRunWithOneTimeGrantRunsOnceUnsandboxed(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "echo hi")
	allowFromRun(t, fx, spec, guard.DecisionAllowOnce)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.Equal(t, 0, res.ExitCode)
	require.Equal(t, "hi\n", res.Stdout)
	require.False(t, res.Sandboxed)

	_, err = fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "a one-time grant is spent by its first run")
}

func TestRunWithAlwaysGrantRunsRepeatedly(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "echo again")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	for range 3 {
		res, err := fx.exec.Run(context.Background(), spec)
		require.NoError(t, err)
		require.Equal(t, "again\n", res.Stdout)
	}
}

func TestRunReportsExitCodeAndStderrWithoutAnError(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "echo oops >&2; exit 3")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err, "a failing command is a result, not a Go error")
	require.Equal(t, 3, res.ExitCode)
	require.Equal(t, "oops\n", res.Stderr)
	require.Empty(t, res.Stdout)
	require.False(t, res.TimedOut)
}

func TestRunScrubsTheEnvironment(t *testing.T) {
	const secretName = "IWF_GUARD_TEST_SECRET"
	t.Setenv(secretName, "s3cr3t-value-7731")
	fx := newExecFixture(t)
	spec := command(fx.fixture, "env")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.NotContains(t, res.Stdout, "s3cr3t-value-7731", "the parent's secret must not reach the child")
	require.NotContains(t, res.Stdout, secretName)

	allowed := map[string]bool{"PATH": true, "HOME": true, "LANG": true, "PWD": true, "OLDPWD": true, "SHLVL": true, "_": true}
	seen := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(res.Stdout), "\n") {
		name, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		require.True(t, allowed[name], "unexpected variable %s in the child environment", name)
		seen[name] = value
	}
	require.Equal(t, "/usr/bin:/bin", seen["PATH"])
	require.Equal(t, fx.root, seen["HOME"])
	require.Equal(t, "C", seen["LANG"])
}

func TestRunKillsTheWholeProcessGroupOnTimeout(t *testing.T) {
	fx := newExecFixture(t)
	hb := filepath.Join(fx.root, "hb")
	spec := command(fx.fixture, heartbeatCommand(hb, "sleep 30"))
	spec.Timeout = 400 * time.Millisecond
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.TimedOut)
	require.Equal(t, -1, res.ExitCode, "a killed process has no exit status")
	assertNoSurvivor(t, hb)
}

func TestRunKillsBackgroundChildrenWhenTheCommandExits(t *testing.T) {
	fx := newExecFixture(t)
	hb := filepath.Join(fx.root, "hb")
	spec := command(fx.fixture, heartbeatCommand(hb, "sleep 0.3; echo done"))
	spec.Timeout = 5 * time.Second
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.False(t, res.TimedOut, "a background child must not keep the run waiting until its timeout")
	require.Equal(t, "done\n", res.Stdout)
	assertNoSurvivor(t, hb)
}

func TestRunCapsEachOutputStreamAndReportsTruncation(t *testing.T) {
	fx := newExecFixture(t)
	flood := "yes o | head -c 300000; yes e | head -c 300000 1>&2"
	spec := command(fx.fixture, flood)
	spec.MaxOutputBytes = 1000
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err, "the child must finish: the executor keeps draining past the cap")
	require.Equal(t, 0, res.ExitCode)
	require.Len(t, res.Stdout, 1000)
	require.Len(t, res.Stderr, 1000)
	require.True(t, res.Truncated)
}

func TestRunDefaultOutputCapIs64KiB(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "yes o | head -c 200000")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.Len(t, res.Stdout, 64<<10)
	require.True(t, res.Truncated)
}

func TestRunBelowTheCapIsNotTruncated(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "echo small")
	spec.MaxOutputBytes = 1000
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.Equal(t, "small\n", res.Stdout)
	require.False(t, res.Truncated)
}

func TestRunTimeoutKillsTheCommandAndReportsIt(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "sleep 30")
	spec.Timeout = 200 * time.Millisecond
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	start := time.Now()
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.TimedOut)
	require.Equal(t, -1, res.ExitCode)
	require.Less(t, time.Since(start), 10*time.Second)
}

func TestRunCancelledContextKillsTheCommandAndReturnsAnError(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "sleep 30")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := fx.exec.Run(ctx, spec)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestRunRejectsInvalidSpecsBeforeAnything(t *testing.T) {
	fx := newExecFixture(t)
	outsideRoot := filepath.Join(fx.base, "outside")
	missing := filepath.Join(fx.base, "data", "missing")
	cases := []struct {
		name    string
		spec    func() guard.Spec
		wantErr error
	}{
		{"command and argv together", func() guard.Spec {
			s := command(fx.fixture, "true")
			s.Argv = []string{"/bin/true"}
			return s
		}, guard.ErrInvalidRequest},
		{"neither command nor argv", func() guard.Spec { return guard.Spec{Actor: "bot1", Root: fx.root} }, guard.ErrInvalidRequest},
		{"relative argv0", func() guard.Spec {
			return guard.Spec{Actor: "bot1", Root: fx.root, Argv: []string{"true"}}
		}, guard.ErrInvalidRequest},
		{"timeout above the maximum", func() guard.Spec {
			s := command(fx.fixture, "true")
			s.Timeout = guard.MaxTimeout + time.Second
			return s
		}, guard.ErrInvalidRequest},
		{"negative timeout", func() guard.Spec {
			s := command(fx.fixture, "true")
			s.Timeout = -time.Second
			return s
		}, guard.ErrInvalidRequest},
		{"negative output cap", func() guard.Spec {
			s := command(fx.fixture, "true")
			s.MaxOutputBytes = -1
			return s
		}, guard.ErrInvalidRequest},
		{"output cap above the ceiling", func() guard.Spec {
			s := command(fx.fixture, "true")
			s.MaxOutputBytes = guard.MaxOutputCeiling + 1
			return s
		}, guard.ErrInvalidRequest},
		{"empty actor", func() guard.Spec {
			s := command(fx.fixture, "true")
			s.Actor = " "
			return s
		}, guard.ErrInvalidRequest},
		{"root of another directory", func() guard.Spec {
			return guard.Spec{Actor: "bot1", Root: outsideRoot, Command: "true"}
		}, guard.ErrOutsideRoot},
		{"root that does not exist", func() guard.Spec {
			return guard.Spec{Actor: "bot1", Root: missing, Command: "true"}
		}, guard.ErrInvalidRoot},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fx.exec.Run(context.Background(), tc.spec())
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
	require.Empty(t, fx.audit.Events(), "an invalid spec must not reach the audit log or the process layer")
}

func TestArgvIsAuthorizedAsQuotedArguments(t *testing.T) {
	fx := newExecFixture(t)
	spec := guard.Spec{Actor: "bot1", Root: fx.root, Argv: []string{"/bin/echo", "a b"}}
	_, err := fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrPermissionRequired)

	_, found, err := fx.store.Pending(context.Background(), "bot1", guard.ActionExec, `argv:"/bin/echo" "a b"`)
	require.NoError(t, err)
	require.True(t, found, "argv is matched as each argument quoted and joined by spaces")
}

func TestCommandThatCannotStartReturnsAnErrorAndIsAudited(t *testing.T) {
	fx := newExecFixture(t)
	spec := guard.Spec{Actor: "bot1", Root: fx.root, Argv: []string{"/nonexistent/tool-xyz"}}
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.Error(t, err)
	require.NotErrorIs(t, err, guard.ErrPermissionRequired)
	require.Equal(t, guard.Result{}, res)
	finished := runEvents(fx.audit, guard.OutcomeError)
	require.Len(t, finished, 1, "a run that failed to start is still closed in the audit log")
}

func TestEveryRunIsAuditedWithItsOutcome(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "exit 4")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.Equal(t, 4, res.ExitCode)

	started := runEvents(fx.audit, guard.OutcomeRunStarted)
	finished := runEvents(fx.audit, guard.OutcomeRunFinished)
	require.Len(t, started, 1)
	require.Len(t, finished, 1)
	require.NotEmpty(t, started[0].RunID)
	require.Equal(t, started[0].RunID, finished[0].RunID)
	require.Equal(t, "bot1", finished[0].Actor)
	require.Equal(t, "exit 4", finished[0].Target)
	require.Equal(t, 4, finished[0].ExitCode)
	require.False(t, finished[0].Sandboxed)
	require.NoError(t, finished[0].Err)
}

func TestCommandDoesNotRunWhenItsStartCannotBeAudited(t *testing.T) {
	fx := newExecFixture(t)
	marker := filepath.Join(fx.root, "marker")
	spec := command(fx.fixture, "touch "+marker)
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	ex := buildExecutor(t, fx.g, auditFailsOn{inner: fx.audit, outcome: guard.OutcomeRunStarted})
	_, err := ex.Run(context.Background(), spec)
	require.ErrorContains(t, err, "disk full")
	require.NoFileExists(t, marker, "without a start record the command must not run")
}

func TestFailedEndAuditIsReturnedButTheRunHappened(t *testing.T) {
	fx := newExecFixture(t)
	marker := filepath.Join(fx.root, "marker")
	spec := command(fx.fixture, "touch "+marker)
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	ex := buildExecutor(t, fx.g, auditFailsOn{inner: fx.audit, outcome: guard.OutcomeRunFinished})
	res, err := ex.Run(context.Background(), spec)
	require.ErrorContains(t, err, "disk full")
	require.Equal(t, 0, res.ExitCode)
	require.FileExists(t, marker)
}

func TestAuthorizationStoreFailureNeverRunsTheCommand(t *testing.T) {
	storeErr := errors.New("database is locked")
	fx := newFixture(t)
	marker := filepath.Join(fx.root, "marker")
	store := failingStore{PermissionStore: fx.store, fail: "find", err: storeErr}
	g, err := guard.NewGuard(guard.Config{
		Roots: func(_ context.Context, actor string) (string, error) {
			if actor == "bot1" {
				return fx.root, nil
			}
			return "", errors.New("unknown actor")
		},
		Store:   store,
		Auditor: fx.audit,
		Clock:   fixedClock{},
	})
	require.NoError(t, err)
	ex := buildExecutor(t, g, fx.audit)

	_, err = ex.Run(context.Background(), command(fx, "touch "+marker))
	require.ErrorIs(t, err, storeErr)
	require.NoFileExists(t, marker)
}

func TestFailingSandboxSelfTestFallsBackToGrantsAndNeverRunsFree(t *testing.T) {
	broken := &fakeSandbox{name: "broken", wrap: func(_ int32, _ guard.Confinement, _ []string) ([]string, error) {
		return []string{"/bin/false"}, nil
	}}
	fx := newExecFixture(t, broken)
	marker := filepath.Join(fx.root, "marker")
	spec := command(fx.fixture, "touch "+marker)

	_, err := fx.exec.Run(context.Background(), spec)
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "a failed self-test must not confine nor run anything free")
	require.NoFileExists(t, marker)
	require.Len(t, runEvents(fx.audit, guard.OutcomeSandboxUnavailable), 1)

	allowFromRun(t, fx, spec, guard.DecisionAllowOnce)
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.False(t, res.Sandboxed)
	require.FileExists(t, marker)
}

func TestSandboxedRunNeedsNoGrantAndIsAudited(t *testing.T) {
	sb := identitySandbox()
	fx := newExecFixture(t, sb)
	marker := filepath.Join(fx.root, "marker")
	spec := guard.Spec{Actor: "bot1", Root: fx.root, Command: "touch " + marker}

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.Sandboxed)
	require.FileExists(t, marker)

	require.Empty(t, runEvents(fx.audit, guard.OutcomeRequested), "a sandboxed run asks no permission")
	require.Len(t, runEvents(fx.audit, guard.OutcomeSandboxReady), 1)
	finished := runEvents(fx.audit, guard.OutcomeRunFinished)
	require.Len(t, finished, 1)
	require.True(t, finished[0].Sandboxed)

	confs := sb.confinements()
	last := confs[len(confs)-1]
	require.Equal(t, fx.root, last.Root, "the sandbox confines the run to the actor's root")
	require.False(t, last.AllowNetwork, "the network stays cut off unless it was granted")
}

func TestSandboxWrapFailureAfterProbeFailsClosed(t *testing.T) {
	flaky := &fakeSandbox{name: "flaky", wrap: func(call int32, _ guard.Confinement, argv []string) ([]string, error) {
		if call == 1 {
			return argv, nil // the self-test passes
		}
		return nil, errors.New("sandbox vanished")
	}}
	fx := newExecFixture(t, flaky)
	marker := filepath.Join(fx.root, "marker")

	_, err := fx.exec.Run(context.Background(), command(fx.fixture, "touch "+marker))
	require.ErrorContains(t, err, "sandbox vanished")
	require.NoFileExists(t, marker, "a sandbox that stops wrapping must not let the command run unconfined")
}

func TestSandboxIsProbedOnceUnderConcurrency(t *testing.T) {
	sb := identitySandbox()
	fx := newExecFixture(t, sb)
	spec := command(fx.fixture, "echo ok")

	const runs = 8
	errs := make([]error, runs)
	outs := make([]string, runs)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := fx.exec.Run(context.Background(), spec)
			errs[i] = err
			outs[i] = res.Stdout
		}()
	}
	wg.Wait()
	for i := range runs {
		require.NoError(t, errs[i])
		require.Equal(t, "ok\n", outs[i])
	}
	probes := 0
	for _, c := range sb.confinements() {
		if c.Root != fx.root {
			probes++
		}
	}
	require.Equal(t, 1, probes, "the self-test runs once, however many runs start together")
}

func TestOneTimeGrantIsSpentOnceUnderConcurrentRuns(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "echo once")
	allowFromRun(t, fx, spec, guard.DecisionAllowOnce)

	const runs = 6
	var succeeded atomic.Int32
	var wg sync.WaitGroup
	for range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := fx.exec.Run(context.Background(), spec)
			if err == nil {
				succeeded.Add(1)
				return
			}
			if !errors.Is(err, guard.ErrPermissionRequired) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), succeeded.Load(), "a one-time grant runs its command exactly once")
}

func TestAlwaysGrantedRunsUnderConcurrency(t *testing.T) {
	fx := newExecFixture(t)
	spec := command(fx.fixture, "echo shared")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	const runs = 8
	var wg sync.WaitGroup
	var failures atomic.Int32
	for range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 3 {
				res, err := fx.exec.Run(context.Background(), spec)
				if err != nil || res.Stdout != "shared\n" {
					failures.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	require.Zero(t, failures.Load())
	require.Len(t, runEvents(fx.audit, guard.OutcomeRunFinished), runs*3)
}

func TestNewExecutorRequiresItsDependencies(t *testing.T) {
	fx := newFixture(t)
	valid := guard.ExecConfig{Guard: fx.g, Auditor: fx.audit, Clock: fixedClock{}, IDs: &seqIDs{}}

	missing := []guard.ExecConfig{
		{Auditor: fx.audit, Clock: fixedClock{}, IDs: &seqIDs{}},
		{Guard: fx.g, Clock: fixedClock{}, IDs: &seqIDs{}},
		{Guard: fx.g, Auditor: fx.audit, IDs: &seqIDs{}},
		{Guard: fx.g, Auditor: fx.audit, Clock: fixedClock{}},
	}
	for i, cfg := range missing {
		_, err := guard.NewExecutor(cfg)
		require.ErrorIs(t, err, guard.ErrInvalidConfig, "case %d", i)
	}

	cfg := valid
	cfg.Sandboxes = []guard.Sandbox{nil}
	_, err := guard.NewExecutor(cfg)
	require.ErrorIs(t, err, guard.ErrInvalidConfig)

	_, err = guard.NewExecutor(valid)
	require.NoError(t, err)
}
