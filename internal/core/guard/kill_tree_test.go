//go:build unix

package guard_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// requireSetsid skips the test where the setsid utility, which detaches a child from the process group, is missing.
func requireSetsid(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid detaches the escaping child in these tests")
	}
}

// escapingChild is a shell snippet that starts a child with setsid: the child leaves the command's process group and,
// because it inherits the command's stdout, keeps the output pipe open. The child writes its pid to pidFile first.
func escapingChild(pidFile string) string {
	return fmt.Sprintf("setsid sh -c 'echo $$ > %s; exec sleep 20' &", pidFile)
}

// readPID waits until pidFile holds a pid and returns it.
func readPID(t *testing.T, pidFile string) int {
	t.Helper()
	var raw string
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(pidFile)
		raw = strings.TrimSpace(string(data))
		return err == nil && raw != ""
	}, 5*time.Second, 10*time.Millisecond, "the child never wrote its pid")
	pid, err := strconv.Atoi(raw)
	require.NoError(t, err)
	return pid
}

// processGone reports whether pid no longer runs: it does not exist, or it is a zombie that was killed and is only
// waiting to be reaped.
func processGone(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil {
		return true
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	closing := strings.LastIndexByte(string(raw), ')')
	fields := strings.Fields(string(raw)[closing+1:])
	return len(fields) > 0 && fields[0] == "Z"
}

// requireGone waits until pid is gone. It polls, so a slow kill does not flake the test.
func requireGone(t *testing.T, pid int) {
	t.Helper()
	require.Eventually(t, func() bool { return processGone(pid) }, 5*time.Second, 20*time.Millisecond,
		"process %d survived the run", pid)
}

// A child that left the process group with setsid is killed when the command times out.
func TestRunKillsASetsidChildOnTimeout(t *testing.T) {
	requireSetsid(t)
	fx := newExecFixture(t)
	pidFile := filepath.Join(fx.root, "child.pid")
	spec := command(fx.fixture, escapingChild(pidFile)+" sleep 30")
	spec.Timeout = 400 * time.Millisecond
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	start := time.Now()
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.TimedOut)
	require.Less(t, time.Since(start), 5*time.Second)
	requireGone(t, readPID(t, pidFile))
}

// The same holds when the caller cancels: the run returns the cancellation and the child is gone.
func TestRunKillsASetsidChildOnCancel(t *testing.T) {
	requireSetsid(t)
	fx := newExecFixture(t)
	pidFile := filepath.Join(fx.root, "child.pid")
	spec := command(fx.fixture, escapingChild(pidFile)+" sleep 30")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := fx.exec.Run(ctx, spec)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(start), 5*time.Second)
	requireGone(t, readPID(t, pidFile))
}

// A command that prints its result and exits succeeds at once even though a setsid child still holds its stdout. The
// child is killed afterwards.
func TestRunSucceedsQuicklyWhenACommandLeavesASetsidChildAndExits(t *testing.T) {
	requireSetsid(t)
	fx := newExecFixture(t)
	pidFile := filepath.Join(fx.root, "child.pid")
	spec := command(fx.fixture, escapingChild(pidFile)+" while [ ! -s "+pidFile+" ]; do :; done; echo '{\"ok\":true}'")
	spec.Timeout = 10 * time.Second
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	start := time.Now()
	res, err := fx.exec.Run(context.Background(), spec)
	elapsed := time.Since(start)
	require.NoError(t, err)
	require.False(t, res.TimedOut)
	require.Equal(t, 0, res.ExitCode)
	require.Equal(t, "{\"ok\":true}\n", res.Stdout)
	require.Less(t, elapsed, 2*time.Second, "the call waited for the output pipe instead of finishing with the command")
	requireGone(t, readPID(t, pidFile))
}

// A double-forked daemon that inherits stdout is orphaned before the timeout, so the tree no longer reaches it. It is
// still killed, because it holds the output pipe.
func TestRunKillsADoubleForkedDaemonOnTimeout(t *testing.T) {
	requireSetsid(t)
	fx := newExecFixture(t)
	pidFile := filepath.Join(fx.root, "daemon.pid")
	spec := command(fx.fixture, "("+escapingChild(pidFile)+") ; sleep 30")
	spec.Timeout = 400 * time.Millisecond
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.TimedOut)
	requireGone(t, readPID(t, pidFile))
}

// requireGoroutinesSettled waits until the goroutine count is back to before. It polls by hand: require.Eventually runs
// its condition in a goroutine of its own, which would count itself.
func requireGoroutinesSettled(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	require.LessOrEqual(t, runtime.NumGoroutine(), before, "goroutines started by the run are still alive")
}

// Every run returns the goroutines it started: after many runs, with and without escaping children, the count settles
// back to where it was.
func TestRunLeavesNoGoroutinesBehind(t *testing.T) {
	requireSetsid(t)
	fx := newExecFixture(t)
	pidFile := filepath.Join(fx.root, "child.pid")
	quick := command(fx.fixture, "rm -f "+pidFile+"; "+escapingChild(pidFile)+" while [ ! -s "+pidFile+" ]; do :; done; echo ok")
	quick.Timeout = 10 * time.Second
	slow := command(fx.fixture, "sleep 30")
	slow.Timeout = 100 * time.Millisecond
	allowFromRun(t, fx, quick, guard.DecisionAllowAlways)
	allowFromRun(t, fx, slow, guard.DecisionAllowAlways)
	before := runtime.NumGoroutine()

	for range 3 {
		_, err := fx.exec.Run(context.Background(), quick)
		require.NoError(t, err)
		_, err = fx.exec.Run(context.Background(), slow)
		require.NoError(t, err)
	}
	requireGoroutinesSettled(t, before)
}

// A child that closed its output and lives on after the command exits is re-parented, so only the samples taken while
// the command lived can find it. The command lives long enough for the sampler to see the child.
func TestRunKillsASetsidChildThatClosedItsOutputAfterTheCommandExits(t *testing.T) {
	requireSetsid(t)
	fx := newExecFixture(t)
	pidFile := filepath.Join(fx.root, "child.pid")
	child := fmt.Sprintf("setsid sh -c 'echo $$ > %s; exec sleep 20' >/dev/null 2>&1 &", pidFile)
	spec := command(fx.fixture, child+" sleep 0.5; echo done")
	spec.Timeout = 10 * time.Second
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	start := time.Now()
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.False(t, res.TimedOut)
	require.Equal(t, "done\n", res.Stdout)
	require.Less(t, time.Since(start), 5*time.Second)
	requireGone(t, readPID(t, pidFile))
}
