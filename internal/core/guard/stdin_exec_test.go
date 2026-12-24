package guard_test

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// stdinMarker is a value that must reach the command on its standard input and nowhere else.
const stdinMarker string = "STDIN-MARKER-9c1e"

// argvSpec returns a spec for bot1 that runs argv in its root with the given standard input.
func argvSpec(fx execFixture, stdin []byte, argv ...string) guard.Spec {
	return guard.Spec{Actor: "bot1", Root: fx.root, Argv: argv, Stdin: stdin}
}

func TestStdinReachesTheCommandUnchanged(t *testing.T) {
	fx := newExecFixture(t)
	input := "\"$(touch marker)` `\nsecond line; rm -rf x\n"
	spec := argvSpec(fx, []byte(input), "/bin/cat")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.Equal(t, input, res.Stdout, "the input arrives byte for byte")
	require.NoFileExists(t, filepath.Join(fx.root, "marker"), "the input is data, never a command")
}

func TestNoStdinKeepsDevNull(t *testing.T) {
	for _, stdin := range [][]byte{nil, {}} {
		fx := newExecFixture(t)
		spec := argvSpec(fx, stdin, "/bin/cat")
		spec.Timeout = 5 * time.Second
		allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

		res, err := fx.exec.Run(context.Background(), spec)
		require.NoError(t, err)
		require.False(t, res.TimedOut, "cat must see end of file at once")
		require.Empty(t, res.Stdout)
	}
}

func TestStdinAtTheCapIsDeliveredAndOverTheCapIsRefusedBeforeAnything(t *testing.T) {
	fx := newExecFixture(t)
	atCap := bytes.Repeat([]byte("a"), guard.MaxStdinBytes)
	spec := argvSpec(fx, atCap, "/bin/cat")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.Len(t, res.Stdout, guard.MaxStdinBytes)
	require.False(t, res.Truncated)

	marker := filepath.Join(fx.root, "marker")
	tooBig := argvSpec(fx, bytes.Repeat([]byte("a"), guard.MaxStdinBytes+1), "/bin/sh", "-c", "touch "+marker)
	_, err = fx.exec.Run(context.Background(), tooBig)
	require.ErrorIs(t, err, guard.ErrInvalidRequest)
	require.NoFileExists(t, marker, "an oversized input must stop the run before the command starts")
	require.Len(t, runEvents(fx.audit, guard.OutcomeRunStarted), 1, "only the accepted run was started")
}

func TestStdinIgnoredByTheCommandDoesNotBlockTheRun(t *testing.T) {
	fx := newExecFixture(t)
	spec := argvSpec(fx, bytes.Repeat([]byte("x"), guard.MaxStdinBytes), "/bin/sh", "-c", "sleep 0.2; echo done")
	spec.Timeout = 5 * time.Second
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)
	before := runtime.NumGoroutine()

	started := time.Now()
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.False(t, res.TimedOut)
	require.Equal(t, "done\n", res.Stdout)
	require.Less(t, time.Since(started), 4*time.Second, "the run ends with the command, not with the input")
	requireGoroutinesSettled(t, before)
}

func TestStdinClosedEarlyByTheCommandIsNotAnError(t *testing.T) {
	fx := newExecFixture(t)
	spec := argvSpec(fx, bytes.Repeat([]byte("y"), guard.MaxStdinBytes), "/bin/sh", "-c", "head -c 1 >/dev/null; echo ok")
	spec.Timeout = 5 * time.Second
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)
	before := runtime.NumGoroutine()

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err, "a reader that stops early is the command's choice, not a failed run")
	require.Equal(t, 0, res.ExitCode)
	require.Equal(t, "ok\n", res.Stdout)
	requireGoroutinesSettled(t, before)
}

func TestStdinDoesNotHoldTheRunPastATimeout(t *testing.T) {
	fx := newExecFixture(t)
	spec := argvSpec(fx, bytes.Repeat([]byte("z"), guard.MaxStdinBytes), "/bin/sh", "-c", "sleep 30")
	spec.Timeout = 300 * time.Millisecond
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)
	before := runtime.NumGoroutine()

	started := time.Now()
	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.True(t, res.TimedOut)
	require.Less(t, time.Since(started), 5*time.Second)
	requireGoroutinesSettled(t, before)
}

func TestAGrantCoversTheCommandLineNotItsInput(t *testing.T) {
	fx := newExecFixture(t)
	allowFromRun(t, fx, argvSpec(fx, []byte("one"), "/bin/cat"), guard.DecisionAllowOnce)

	res, err := fx.exec.Run(context.Background(), argvSpec(fx, []byte("two"), "/bin/cat"))
	require.NoError(t, err, "the one-time grant for the command line covers a run with other input")
	require.Equal(t, "two", res.Stdout)

	_, err = fx.exec.Run(context.Background(), argvSpec(fx, []byte("three"), "/bin/cat"))
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "the grant was spent; new input is not a new grant")
	pending, found, err := fx.store.Pending(context.Background(), "bot1", guard.ActionExec, `argv:"/bin/cat"`)
	require.NoError(t, err)
	require.True(t, found, "the request for the new input is for the same command line")
	require.Equal(t, `argv:"/bin/cat"`, pending.Request.Target)
}

func TestStdinIsNeverInTheAuthorizedTargetArgvOrEnvironment(t *testing.T) {
	fx := newExecFixture(t)
	spec := argvSpec(fx, []byte(stdinMarker), "/usr/bin/env")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)

	res, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	require.NotContains(t, res.Stdout, stdinMarker, "the input is not put in the environment")
	for _, event := range fx.audit.Events() {
		require.NotContains(t, event.Target, stdinMarker, "the authorized target is the command line only")
	}
}

func TestStdinIsNeverInAnyAuditEvent(t *testing.T) {
	fx := newExecFixture(t)
	spec := argvSpec(fx, []byte(stdinMarker), "/bin/sh", "-c", "exit 4")
	allowFromRun(t, fx, spec, guard.DecisionAllowAlways)
	_, err := fx.exec.Run(context.Background(), spec)
	require.NoError(t, err)
	_, err = fx.exec.Run(context.Background(), argvSpec(fx, []byte(stdinMarker), "/nonexistent/prog"))
	require.Error(t, err)

	events := fx.audit.Events()
	require.NotEmpty(t, events)
	for _, event := range events {
		require.NotContains(t, fmt.Sprintf("%+v", event), stdinMarker, "audit records never carry the input")
	}
}

func TestStdinReachesASandboxedCommandWithoutAGrant(t *testing.T) {
	fx := newExecFixture(t, identitySandbox())
	res, err := fx.exec.Run(context.Background(), argvSpec(fx, []byte("in-sandbox"), "/bin/cat"))
	require.NoError(t, err, "a sandboxed command needs no grant")
	require.True(t, res.Sandboxed)
	require.Equal(t, "in-sandbox", res.Stdout)
}

func TestStdinReachesACommandInsideBubblewrap(t *testing.T) {
	fx := sandboxedFixture(t)
	input := "bwrap input " + strings.Repeat("q", 100)
	res := requireSandboxed(t, fx, argvSpec(fx, []byte(input), "/bin/cat"))
	require.Equal(t, input, res.Stdout)
}
