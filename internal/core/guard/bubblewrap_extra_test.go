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
		Sandboxes: guard.DefaultSandboxes(),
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

// TestBubblewrapHidesAnAssignedWorkspaceFromCommands: an assigned workspace, even a writable one, is not in the sandbox: a
// command can neither read nor write it, and the host folder is untouched. The file tools reach it, not the commands.
func TestBubblewrapHidesAnAssignedWorkspaceFromCommands(t *testing.T) {
	fx := newExtraFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(fx.ws, "data.txt"), []byte("WORKSPACE-DATA\n"), 0o644))
	ex := extraSandboxExec(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: true}))

	read := runInSandbox(t, ex, fx, "cat /workspaces/1/data.txt")
	require.NotEqual(t, 0, read.ExitCode, "an assigned workspace is not mounted in the sandbox")
	require.NotContains(t, read.Stdout, "WORKSPACE-DATA")

	write := runInSandbox(t, ex, fx, "touch /workspaces/1/new.txt")
	require.NotEqual(t, 0, write.ExitCode, "a writable workspace is not mounted either")
	require.NoFileExists(t, filepath.Join(fx.ws, "new.txt"), "the host workspace is untouched")
}

// TestBubblewrapLetsCommandsChangeAWorkspaceInsideTheBotDirectory: the bot's directory has full access, so a read-only workspace
// inside it is changed by a sandboxed command as the bot's own files are. The command sees the directory at its sandbox root.
func TestBubblewrapLetsCommandsChangeAWorkspaceInsideTheBotDirectory(t *testing.T) {
	fx := newExtraFixture(t)
	shared := filepath.Join(fx.root, "shared")
	require.NoError(t, os.MkdirAll(shared, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(shared, "doc.md"), []byte("old\n"), 0o644))
	ex := extraSandboxExec(t, fx, assigned(guard.ExtraRoot{Path: shared, Write: false}))

	res := runInSandbox(t, ex, fx, "echo edited > shared/doc.md && cat shared/doc.md")

	require.Equal(t, 0, res.ExitCode, "the command changes the file inside the bot directory: %s", res.Stderr)
	data, err := os.ReadFile(filepath.Join(shared, "doc.md"))
	require.NoError(t, err)
	require.Equal(t, "edited\n", string(data))
}

// TestBubblewrapMountsNothingWithoutAnAssignment: with no assigned workspace the mount point does not exist in the sandbox.
func TestBubblewrapMountsNothingWithoutAnAssignment(t *testing.T) {
	fx := newExtraFixture(t)
	ex := extraSandboxExec(t, fx, nil)

	res := runInSandbox(t, ex, fx, "cat "+fx.ws+"/src/main.go")

	require.NotEqual(t, 0, res.ExitCode, "a folder that was not assigned is not in the sandbox")
}
