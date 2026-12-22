package bots_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

func TestBashWithoutSandboxNeverRunsWithoutPermission(t *testing.T) {
	f := newToolFixture(t)

	_, err := f.call("bash", map[string]any{"command": "touch marker"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pending request")
	assert.Contains(t, err.Error(), "do not retry")
	assert.NoFileExists(t, filepath.Join(f.root, "marker"))
	assert.Equal(t, 0, f.runCount(), "the command never started")
}

func TestBashRunsAfterTheUserAllowsTheExactCommandOnly(t *testing.T) {
	f := newToolFixture(t)

	_, err := f.call("bash", map[string]any{"command": "touch marker"})
	require.Error(t, err)
	f.allow(guard.ActionExec, "touch marker", guard.DecisionAllowOnce)

	out, err := f.call("bash", map[string]any{"command": "touch marker"})
	require.NoError(t, err)
	assert.Contains(t, out, "exit_code: 0")
	assert.FileExists(t, filepath.Join(f.root, "marker"))

	_, err = f.call("bash", map[string]any{"command": "touch other"})
	require.Error(t, err, "a grant for one command line does not cover another")
	assert.NoFileExists(t, filepath.Join(f.root, "other"))
}

func TestBashRunsInsideTheBotDirectoryAndReportsExitCodeAndOutput(t *testing.T) {
	f := newToolFixture(t, passThroughSandbox{})

	out, err := f.call("bash", map[string]any{"command": "pwd; echo out; echo err >&2; exit 3"})
	require.NoError(t, err, "a non-zero exit is a result, not an error")
	assert.Contains(t, out, "exit_code: 3")
	assert.Contains(t, out, "sandboxed: true")
	assert.Contains(t, out, f.root)
	assert.Contains(t, out, "out")
	assert.Contains(t, out, "err")
}

func TestBashCapsOutputAndSaysSo(t *testing.T) {
	f := newToolFixture(t, passThroughSandbox{})

	out, err := f.call("bash", map[string]any{"command": "yes x | head -c 70000"})
	require.NoError(t, err)
	assert.Contains(t, out, "output_truncated: true")
}

func TestBashTimeoutKillsTheCommand(t *testing.T) {
	f := newToolFixture(t, passThroughSandbox{})

	started := time.Now()
	out, err := f.call("bash", map[string]any{"command": "sleep 5", "timeout_seconds": 1})
	require.NoError(t, err)
	assert.Contains(t, out, "timed_out: true")
	assert.Less(t, time.Since(started), 4*time.Second)
}

func TestBashRejectsTimeoutsAboveTenMinutesAndNegativeOnes(t *testing.T) {
	f := newToolFixture(t, passThroughSandbox{})

	_, err := f.call("bash", map[string]any{"command": "true", "timeout_seconds": 601})
	require.Error(t, err)
	_, err = f.call("bash", map[string]any{"command": "true", "timeout_seconds": -1})
	require.Error(t, err)
}

func TestBashAllowNetworkNeedsTheUsersPermissionBeforeItRuns(t *testing.T) {
	f := newToolFixture(t, passThroughSandbox{})

	_, err := f.call("bash", map[string]any{"command": "touch marker", "allow_network": true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network")
	assert.Contains(t, err.Error(), "pending request")
	assert.NoFileExists(t, filepath.Join(f.root, "marker"))

	f.allow(guard.ActionNet, "touch marker", guard.DecisionAllowOnce)
	_, err = f.call("bash", map[string]any{"command": "touch marker", "allow_network": true})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(f.root, "marker"))
}

func TestBashInsideBubblewrapRunsWithoutPermissionInItsDirectory(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed; sandboxed bash test skipped")
	}
	f := newToolFixture(t, guard.DefaultSandboxes()...)

	out, err := f.call("bash", map[string]any{"command": "echo sandboxed > inside.txt && cat inside.txt"})
	require.NoError(t, err, "bwrap is installed, so the command runs without a grant")
	assert.Contains(t, out, "sandboxed: true")
	got, readErr := os.ReadFile(filepath.Join(f.root, "inside.txt"))
	require.NoError(t, readErr)
	assert.Equal(t, "sandboxed\n", string(got))
}

func TestBashInsideBubblewrapNeverShowsTheHostDirectory(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed; sandboxed bash test skipped")
	}
	f := newToolFixture(t, guard.DefaultSandboxes()...)

	out, err := f.call("bash", map[string]any{"command": "pwd; echo $HOME; cat missing.txt"})

	require.NoError(t, err)
	assert.Contains(t, out, guard.SandboxRoot)
	assert.NotContains(t, out, f.root, "pwd, HOME and the command's own errors name the fixed path only")
}
