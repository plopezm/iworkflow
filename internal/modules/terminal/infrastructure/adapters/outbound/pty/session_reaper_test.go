//go:build unix

package pty

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/terminal/domain/models"
	outbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// requireClosedWithin fails unless done is closed before the timeout.
func requireClosedWithin(t *testing.T, done <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		require.FailNowf(t, "goroutine still running", "%s did not return", name)
	}
}

// TestClosingASessionEndsItsReaperAndReader checks that the goroutines a session starts (its reaper and its
// output pump) both return once the session is closed, so none of them leaks.
func TestClosingASessionEndsItsReaperAndReader(t *testing.T) {
	adapter := NewAdapter("sh", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })

	session, err := adapter.SpawnCommand(ctx, outbound.CommandSpec{
		Argv: []string{"sleep", "300"},
		Cwd:  t.TempDir(),
		Size: models.TerminalSize{Cols: 80, Rows: 24},
	})
	require.NoError(t, err)
	current, err := adapter.lookup(session.ID)
	require.NoError(t, err)

	require.NoError(t, adapter.Close(ctx, session.ID))

	requireClosedWithin(t, current.reaperDone, "the reaper")
	requireClosedWithin(t, current.pumped, "the output pump")
}

// reapedSession runs argv, waits until its shell is reaped and returns the session. The adapter is shut
// down when the test ends, which also kills anything the command left behind.
func reapedSession(t *testing.T, argv ...string) *session {
	t.Helper()
	adapter := NewAdapter("sh", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	spawned, err := adapter.SpawnCommand(context.Background(), outbound.CommandSpec{
		Argv: argv,
		Cwd:  t.TempDir(),
		Size: models.TerminalSize{Cols: 80, Rows: 24},
	})
	require.NoError(t, err)
	current, err := adapter.lookup(spawned.ID)
	require.NoError(t, err)
	requireClosedWithin(t, current.reaped, "the shell")
	return current
}

// TestASessionKnowsWhetherItsShellLeftProcessesBehind checks what Close needs to decide if it may sweep the
// session: only a shell that exited leaving processes in its session has anything to sweep, because the
// pid of a shell that left none can be reused by an unrelated process.
func TestASessionKnowsWhetherItsShellLeftProcessesBehind(t *testing.T) {
	clean := reapedSession(t, "sh", "-c", "exit 0")
	require.False(t, clean.leftovers, "a shell that left nothing has nothing to sweep")

	messy := reapedSession(t, "sh", "-c", "set -m; sleep 300 & exit 0")
	require.True(t, messy.leftovers, "a shell that left a job in its own process group has something to sweep")
}
