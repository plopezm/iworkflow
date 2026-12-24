package guard_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// extraSandboxExec builds an executor with the platform's sandboxes over the extra roots of lookup. It skips when bwrap is not
// installed, and fails when bwrap is installed but its self-test fails.
func extraSandboxExec(t *testing.T, fx extraFixture, lookup guard.ExtraRootLookup) *guard.Executor {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed; bubblewrap tests skipped")
	}
	g := newExtraGuardWith(t, fx, lookup)
	ex, err := guard.NewExecutor(guard.ExecConfig{
		Guard: g, Auditor: guard.NewMemoryAuditor(), Clock: fixedClock{}, IDs: &seqIDs{},
		Sandboxes: guard.DefaultSandboxes(), Extra: lookup,
	})
	require.NoError(t, err)
	return ex
}

// runInSandbox runs command in the bot's root and requires the sandbox to confine it.
func runInSandbox(t *testing.T, ex *guard.Executor, fx extraFixture, command string) guard.Result {
	t.Helper()
	res, err := ex.Run(context.Background(), guard.Spec{Actor: "bot1", Root: fx.root, Command: command})
	require.NoError(t, err, "bwrap is installed, so the command runs without a grant")
	require.True(t, res.Sandboxed, "bwrap is installed and passed its self-test, so the run is confined")
	return res
}

// TestBubblewrapReadsAnAssignedWorkspaceAtItsMountPoint: an assigned read-only workspace is readable in the sandbox at
// /workspaces/1, and a write to it fails without touching the host.
func TestBubblewrapReadsAnAssignedWorkspaceAtItsMountPoint(t *testing.T) {
	fx := newExtraFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(fx.ws, "data.txt"), []byte("WORKSPACE-DATA\n"), 0o644))
	ex := extraSandboxExec(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: false}))

	read := runInSandbox(t, ex, fx, "cat /workspaces/1/data.txt")
	require.Equal(t, 0, read.ExitCode)
	require.Equal(t, "WORKSPACE-DATA\n", read.Stdout)

	write := runInSandbox(t, ex, fx, "touch /workspaces/1/new.txt")
	require.NotEqual(t, 0, write.ExitCode, "a read-only workspace is mounted read-only")
	require.NoFileExists(t, filepath.Join(fx.ws, "new.txt"), "the host workspace is untouched")
}

// TestBubblewrapWritesAnAssignedWorkspaceOnlyWhenWriteIsOn: with the write flag the same workspace takes the write.
func TestBubblewrapWritesAnAssignedWorkspaceOnlyWhenWriteIsOn(t *testing.T) {
	fx := newExtraFixture(t)
	ex := extraSandboxExec(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: true}))

	write := runInSandbox(t, ex, fx, "touch /workspaces/1/new.txt")

	require.Equal(t, 0, write.ExitCode)
	require.FileExists(t, filepath.Join(fx.ws, "new.txt"), "a writable workspace reaches the host folder")
}

// TestBubblewrapMountsNothingWithoutAnAssignment: with no assigned workspace the mount point does not exist in the sandbox.
func TestBubblewrapMountsNothingWithoutAnAssignment(t *testing.T) {
	fx := newExtraFixture(t)
	ex := extraSandboxExec(t, fx, nil)

	res := runInSandbox(t, ex, fx, "cat "+fx.ws+"/src/main.go")

	require.NotEqual(t, 0, res.ExitCode, "a folder that was not assigned is not in the sandbox")
}
