//go:build unix

package searxng

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	coreprocess "iworkflow/internal/core/process"
)

// requirePython skips the test where python3 is not installed; the watchdog is python.
func requirePython(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	return python
}

// writeModule writes a python module that the watchdog runs from dir.
func writeModule(t *testing.T, dir string, name string, source string) {
	t.Helper()
	write(t, filepath.Join(dir, name+".py"), source)
}

// startWatched runs module under the watchdog with a pipe the test holds, as the app holds the pipe to its child. The
// child gets its own process group, but not the Linux parent-death signal, so only the watchdog can end it.
func startWatched(t *testing.T, python string, dir string, module string) (*exec.Cmd, io.WriteCloser) {
	t.Helper()
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	command := exec.Command(python, script, module)
	command.Dir = dir
	command.Env = childEnv()
	coreprocess.SetProcessGroup(command)
	stdin, err := command.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, command.Start())
	t.Cleanup(func() { _ = kill(command) })
	return command, stdin
}

// waitInBackground closes the returned channel when command has exited and been reaped.
func waitInBackground(command *exec.Cmd) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		_ = command.Wait()
		close(done)
	}()
	return done
}

func TestWatchdogEndsTheChildAndItsGroupWhenThePipeCloses(t *testing.T) {
	python := requirePython(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	writeModule(t, dir, "sleeper", fmt.Sprintf(`import subprocess, time
grandchild = subprocess.Popen(["sleep", "600"])
open(%q, "w").write(str(grandchild.pid))
time.sleep(600)
`, pidFile))
	command, stdin := startWatched(t, python, dir, "sleeper")
	exited := waitInBackground(command)

	require.Eventually(t, func() bool { _, err := os.Stat(pidFile); return err == nil }, 10*time.Second, 20*time.Millisecond)
	select {
	case <-exited:
		t.Fatal("the child exited while its pipe was open")
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, stdin.Close())

	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the child outlived its closed pipe")
	}
	content, err := os.ReadFile(pidFile)
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(content)))
	require.NoError(t, err)
	assert.Eventually(t, func() bool { return gone(pid) }, 5*time.Second, 10*time.Millisecond, "the grandchild outlived the child's group")
}

func TestWatchdogEndsTheChildWhenItsParentIsKilled(t *testing.T) {
	python := requirePython(t)
	dir := t.TempDir()
	writeModule(t, dir, "sleeper", "import time\ntime.sleep(600)\n")
	binary, err := os.Executable()
	require.NoError(t, err)

	// The parent is a separate process that holds the pipe, as the app does; it is killed, not stopped.
	parent := exec.Command(binary, "-test.run=^TestHelperParent$")
	parent.Env = append(os.Environ(), "IWF_TEST_PARENT_DIR="+dir, "IWF_TEST_PYTHON="+python)
	require.NoError(t, parent.Start())
	parentDone := waitInBackground(parent)
	t.Cleanup(func() { _ = parent.Process.Kill() })

	pidFile := filepath.Join(dir, "child.pid")
	require.Eventually(t, func() bool { _, err := os.Stat(pidFile); return err == nil }, 20*time.Second, 20*time.Millisecond)
	content, err := os.ReadFile(pidFile)
	require.NoError(t, err)
	child, err := strconv.Atoi(strings.TrimSpace(string(content)))
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	require.NoError(t, parent.Process.Signal(syscall.SIGKILL))
	select {
	case <-parentDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the parent did not die")
	}
	assert.Eventually(t, func() bool { return gone(child) }, 10*time.Second, 10*time.Millisecond, "the child outlived its killed parent")
}

// TestHelperParent is not a test: it is the app that the kill test kills. It starts the watched child, holds the pipe, and
// waits to be killed.
func TestHelperParent(t *testing.T) {
	dir := os.Getenv("IWF_TEST_PARENT_DIR")
	if dir == "" {
		return
	}
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	command := exec.Command(os.Getenv("IWF_TEST_PYTHON"), script, "sleeper")
	command.Dir = dir
	command.Env = childEnv()
	stdin, err := command.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, command.Start())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "child.pid"), []byte(strconv.Itoa(command.Process.Pid)), 0o600))
	time.Sleep(time.Hour)
	runtime.KeepAlive(stdin)
}

func TestWatchdogProvidesPwdWhenThePlatformHasNone(t *testing.T) {
	python := requirePython(t)
	dir := t.TempDir()
	// The probe reads the entry the way valkeydb does on a connection error: the user name and the uid.
	writeModule(t, dir, "probe", `import os
import pwd
entry = pwd.getpwuid(os.getuid())
kind = "real" if hasattr(pwd, "__file__") else "stub"
print(kind, bool(entry.pw_name), entry.pw_uid == os.getuid())
`)
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	// Hide pwd the way a platform without it does: importing it fails.
	launcher := fmt.Sprintf("import sys; sys.modules['pwd'] = None; sys.argv = [%q, 'probe']; exec(compile(open(%q).read(), %q, 'exec'))", script, script, script)
	command := exec.Command(python, "-c", launcher)
	command.Dir = dir
	command.Env = childEnv()
	stdin, err := command.StdinPipe()
	require.NoError(t, err)
	output, err := command.CombinedOutput()
	runtime.KeepAlive(stdin)

	require.NoError(t, err, string(output))
	assert.Equal(t, "stub True True", strings.TrimSpace(string(output)))
}
