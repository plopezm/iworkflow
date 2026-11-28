//go:build unix

// Integration tests of SpawnCommand and the exit observer against real programs (printf, sh, sleep).
// Each test owns its adapter and shuts it down, so a failing test cannot leave a process behind.
package terminal_test

import (
	"context"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	outbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/pty"
)

// exitEvent is one call of the exit observer.
type exitEvent struct {
	id   models.TerminalSessionID
	code *int32
}

// newObservedAdapter builds an adapter whose exit observer feeds the returned channel. The adapter is
// shut down when the test ends.
func newObservedAdapter(t *testing.T) (*pty.Adapter, <-chan exitEvent) {
	t.Helper()
	adapter := pty.NewAdapter("sh", nil)
	exits := make(chan exitEvent, 8)
	adapter.SetExitObserver(func(id models.TerminalSessionID, code *int32) {
		exits <- exitEvent{id: id, code: code}
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
		defer cancel()
		require.NoError(t, adapter.Shutdown(ctx))
	})
	return adapter, exits
}

// spawnCommand starts argv in dir with env and returns the session.
func spawnCommand(t *testing.T, adapter *pty.Adapter, dir string, env []outbound.EnvVar, argv ...string) models.TerminalSession {
	t.Helper()
	session, err := adapter.SpawnCommand(context.Background(), outbound.CommandSpec{
		WorkspaceID:   uuid.New(),
		WorkspaceName: "command",
		Argv:          argv,
		Env:           env,
		Cwd:           dir,
		Size:          testSize,
	})
	require.NoError(t, err)
	return session
}

// finishedOutput returns everything a session printed, once it has ended: the scrollback taken when
// the attachment is made plus the live chunks that follow. Both halves are exact, never overlapping.
func finishedOutput(t *testing.T, adapter *pty.Adapter, id models.TerminalSessionID) string {
	t.Helper()
	attachment, err := adapter.Attach(context.Background(), id)
	require.NoError(t, err)
	var collected strings.Builder
	collected.Write(attachment.Scrollback)
	timeout := time.After(waitTimeout)
	for {
		select {
		case chunk, open := <-attachment.Output:
			if !open {
				return collected.String()
			}
			collected.Write(chunk)
		case <-timeout:
			require.FailNow(t, "the output of the command did not end")
		}
	}
}

// receiveExit waits for one exit event and fails on timeout.
func receiveExit(t *testing.T, exits <-chan exitEvent) exitEvent {
	t.Helper()
	select {
	case event := <-exits:
		return event
	case <-time.After(waitTimeout):
		require.FailNow(t, "the exit observer was not called")
		return exitEvent{}
	}
}

func TestSpawnCommandRegistersTheSessionWithItsMetadata(t *testing.T) {
	adapter, _ := newObservedAdapter(t)
	session := spawnCommand(t, adapter, t.TempDir(), nil, "printf", "ready\n")

	require.Equal(t, "command", session.WorkspaceName)
	require.NotEqual(t, uuid.Nil, session.WorkspaceID)
	require.Equal(t, models.TerminalStatusRunning, session.Status)
}

func TestSpawnCommandOutputAppearsInTheAttachment(t *testing.T) {
	adapter, exits := newObservedAdapter(t)
	session := spawnCommand(t, adapter, t.TempDir(), nil, "printf", "cmd_out_%s\\n", "ok")

	require.Contains(t, finishedOutput(t, adapter, session.ID), "cmd_out_ok")
	require.Equal(t, session.ID, receiveExit(t, exits).id)
}

func TestSpawnCommandPassesItsEnvironmentAndTerm(t *testing.T) {
	adapter, exits := newObservedAdapter(t)
	session := spawnCommand(t, adapter, t.TempDir(),
		[]outbound.EnvVar{{Key: "IWF_CMD_PROBE", Value: "visible"}},
		"sh", "-c", `echo probe=$IWF_CMD_PROBE term=$TERM`)

	output := finishedOutput(t, adapter, session.ID)
	require.Contains(t, output, "probe=visible")
	require.Contains(t, output, "term="+termValue)
	require.Equal(t, session.ID, receiveExit(t, exits).id)
}

func TestSpawnCommandRunsInTheGivenCwd(t *testing.T) {
	dir := t.TempDir()
	expected, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	adapter, exits := newObservedAdapter(t)
	session := spawnCommand(t, adapter, dir, nil, "sh", "-c", "pwd -P")

	require.Contains(t, finishedOutput(t, adapter, session.ID), expected)
	receiveExit(t, exits)
}

func TestSpawnCommandReportsExitCodeZeroExactlyOnce(t *testing.T) {
	adapter, exits := newObservedAdapter(t)
	session := spawnCommand(t, adapter, t.TempDir(), nil, "printf", "x")

	event := receiveExit(t, exits)
	require.Equal(t, session.ID, event.id)
	require.NotNil(t, event.code)
	require.Equal(t, int32(0), *event.code)
	waitUntilExited(t, adapter, session.ID)
	select {
	case extra := <-exits:
		require.FailNowf(t, "the observer was called twice", "second call for %v", extra.id)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestSpawnCommandReportsANonZeroExitCode(t *testing.T) {
	adapter, exits := newObservedAdapter(t)
	session := spawnCommand(t, adapter, t.TempDir(), nil, "sh", "-c", "exit 3")

	event := receiveExit(t, exits)
	require.Equal(t, session.ID, event.id)
	require.NotNil(t, event.code)
	require.Equal(t, int32(3), *event.code)
}

func TestClosingALongRunningCommandReportsExitWithoutHanging(t *testing.T) {
	adapter, exits := newObservedAdapter(t)
	session := spawnCommand(t, adapter, t.TempDir(), nil, "sleep", "300")

	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
	require.NoError(t, adapter.Close(ctx, session.ID), "Close must return once the command is reaped")

	event := receiveExit(t, exits)
	require.Equal(t, session.ID, event.id)
	require.Nil(t, event.code, "a command ended by a signal has no exit code")
}

// The shell is reaped when it exits by itself, so its pid may be reused: Close must still find the
// background job it left running, through the session.
func TestCloseKillsBackgroundJobsLeftByAShellThatExited(t *testing.T) {
	adapter := newAdapter(t)
	id := spawnSh(t, adapter, t.TempDir(), "demo")
	require.NoError(t, adapter.Write(context.Background(), id, []byte("nohup sleep 300 >/dev/null 2>&1 & echo bgpid=$!; exit\n")))
	output := finishedOutput(t, adapter, id)
	match := regexp.MustCompile(`bgpid=(\d+)`).FindStringSubmatch(output)
	require.NotNil(t, match, "no background pid in %q", output)
	background, err := strconv.Atoi(match[1])
	require.NoError(t, err)
	require.True(t, isAlive(background))

	require.NoError(t, adapter.Close(context.Background(), id))

	assertDies(t, background)
}

func TestSpawnCommandRejectsAnEmptyArgv(t *testing.T) {
	adapter, _ := newObservedAdapter(t)
	_, err := adapter.SpawnCommand(context.Background(), outbound.CommandSpec{Cwd: t.TempDir(), Size: testSize})
	require.ErrorIs(t, err, terminalerrors.ErrPty)
}
