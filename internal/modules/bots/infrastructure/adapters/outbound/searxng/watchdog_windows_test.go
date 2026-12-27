//go:build windows

package searxng

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// These tests run the watchdog under a Windows python, the one named by IWF_TEST_PYTHON, and skip without it. They never
// install or start SearXNG: the modules they run are small python files written for each test.

// windowsPython returns the Windows python the watchdog tests run under, or skips the test when none is configured.
func windowsPython(t *testing.T) string {
	t.Helper()
	python := os.Getenv("IWF_TEST_PYTHON")
	if python == "" {
		t.Skip("IWF_TEST_PYTHON is not set: point it at a Windows python 3.10 or newer to run the watchdog tests")
	}
	return python
}

// windowsEntry is one process of the table the watchdog reads: its parent pid and creation time in 100-nanosecond ticks.
type windowsEntry struct {
	parent  int64
	created int64
}

// windowsProcessTableProbe prints the process table of watchdog.py's process_table, as [pid, parent, created] triples.
const windowsProcessTableProbe = `
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("watchdog", sys.argv[1])
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
table = module.process_table()
print(json.dumps([[pid, parent, created] for pid, (parent, created) in table.items()]))
`

// windowsDescendantsProbe replaces process_table with a table that records one process at a creation time it does not
// have, and then runs kill_descendants. The process at the right creation time must exit; the other must be left alone.
const windowsDescendantsProbe = `
import importlib.util, json, os, subprocess, sys
spec = importlib.util.spec_from_file_location("watchdog", sys.argv[1])
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
sleeper = [sys.executable, "-I", "-c", "import time; time.sleep(600)"]
right = subprocess.Popen(sleeper)
reused = subprocess.Popen(sleeper)
real = module.process_table()
me = os.getpid()
fake = dict(real)
fake[right.pid] = real[right.pid]
fake[reused.pid] = (me, real[me][1] + 1)
module.process_table = lambda: fake
module.kill_descendants()
try:
    right.wait(timeout=20)
    right_exited = True
except subprocess.TimeoutExpired:
    right_exited = False
print(json.dumps({"right_exited": right_exited, "reused_alive": reused.poll() is None}))
reused.kill()
reused.wait()
if not right_exited:
    right.kill()
`

// runWindowsProbe runs a python probe with the watchdog script as its argument and returns its standard output.
func runWindowsProbe(t *testing.T, python string, probe string, args ...string) string {
	t.Helper()
	command := exec.Command(python, append([]string{"-I", "-c", probe}, args...)...)
	command.Env = childEnv()
	var stderr strings.Builder
	command.Stderr = &stderr
	output, err := command.Output()
	require.NoError(t, err, stderr.String())
	return string(output)
}

// processTableOf reads the process table through watchdog.py's process_table.
func processTableOf(t *testing.T, python string, script string) map[int64]windowsEntry {
	t.Helper()
	var rows [][3]int64
	require.NoError(t, json.Unmarshal([]byte(runWindowsProbe(t, python, windowsProcessTableProbe, script)), &rows))
	table := make(map[int64]windowsEntry, len(rows))
	for _, row := range rows {
		table[row[0]] = windowsEntry{parent: row[1], created: row[2]}
	}
	return table
}

// windowsGone reports whether pid has exited. A pid that cannot be opened has gone; one that is still running is not.
func windowsGone(pid int64) bool {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	event, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && event == windows.WAIT_OBJECT_0
}

// terminatePid kills pid when it still runs. It is cleanup: a failure is not a test failure.
func terminatePid(pid int64) {
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	_ = windows.TerminateProcess(handle, 1)
}

// waitForPid waits for a file that holds a pid, written by a process under test, and returns the pid.
func waitForPid(t *testing.T, name string) int64 {
	t.Helper()
	var pid int64
	require.Eventually(t, func() bool {
		content, err := os.ReadFile(name)
		if err != nil {
			return false
		}
		value, err := strconv.ParseInt(strings.TrimSpace(string(content)), 10, 64)
		if err != nil {
			return false
		}
		pid = value
		return true
	}, 30*time.Second, 20*time.Millisecond, "%s is written", filepath.Base(name))
	return pid
}

// writeModuleFile writes a python module that the watchdog runs from dir.
func writeModuleFile(t *testing.T, dir string, name string, source string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+".py"), []byte(source), 0o600))
}

func TestWindowsProcessTableReadsRealParentsAndCreationTimes(t *testing.T) {
	python := windowsPython(t)
	script, err := writeWatchdog(t.TempDir())
	require.NoError(t, err)
	child := exec.Command(python, "-I", "-c", "import time; time.sleep(60)")
	require.NoError(t, child.Start())
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})

	table := processTableOf(t, python, script)

	self, ok := table[int64(os.Getpid())]
	require.True(t, ok, "the test process is in the table")
	started, ok := table[int64(child.Process.Pid)]
	require.True(t, ok, "a process started by the test is in the table")
	assert.NotZero(t, self.created, "creation times are read, not left at zero")
	assert.Equal(t, int64(os.Getpid()), started.parent, "the parent pid is the process that started the child")
	assert.GreaterOrEqual(t, started.created, self.created, "a child is created after its parent")
}

func TestWindowsDescendantsAreTerminatedWhenTheirParentRunsOut(t *testing.T) {
	python := windowsPython(t)
	script, err := writeWatchdog(t.TempDir())
	require.NoError(t, err)

	var result struct {
		RightExited bool `json:"right_exited"`
		ReusedAlive bool `json:"reused_alive"`
	}
	require.NoError(t, json.Unmarshal([]byte(runWindowsProbe(t, python, windowsDescendantsProbe, script)), &result))

	assert.True(t, result.RightExited, "a descendant at the creation time the table recorded is terminated")
	assert.True(t, result.ReusedAlive, "a pid whose creation time changed since the snapshot is left alone")
}

func TestWindowsWatchdogEndsItsTreeWhenTheModuleFinishes(t *testing.T) {
	python := windowsPython(t)
	dir := t.TempDir()
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	pidFile := filepath.Join(dir, "grandchild.pid")
	writeModuleFile(t, dir, "finisher", fmt.Sprintf(`import subprocess, sys
grandchild = subprocess.Popen([sys.executable, "-I", "-c", "import time; time.sleep(600)"])
open(%q, "w").write(str(grandchild.pid))
`, pidFile))
	command := exec.Command(python, watchedArgs(script, "finisher")...)
	command.Dir = dir
	command.Env = childEnv()

	require.NoError(t, command.Run(), "the watchdog exits with the module's code")
	grandchild := waitForPid(t, pidFile)
	t.Cleanup(func() { terminatePid(grandchild) })

	assert.Eventually(t, func() bool { return windowsGone(grandchild) }, 10*time.Second, 20*time.Millisecond,
		"the grandchild does not outlive the module")
}

// writeOrphanModules writes the modules of the orphan tests. The intermediate starts a grandchild, writes its pid to the
// file named by IWF_TEST_PIDFILE, and exits: the grandchild's parent is dead from then on. The orphaner runs the intermediate
// and ends at once, or holds the watchdog open with hold.
func writeOrphanModules(t *testing.T, dir string) {
	t.Helper()
	writeModuleFile(t, dir, "inter", `import os, subprocess, sys
g = subprocess.Popen([sys.executable, "-I", "-c", "import time; time.sleep(600)"])
open(os.environ["IWF_TEST_PIDFILE"], "w").write(str(g.pid))
`)
	writeModuleFile(t, dir, "orphanfinish", `import subprocess, sys
subprocess.Popen([sys.executable, "-I", "inter.py"]).wait()
`)
	writeModuleFile(t, dir, "orphanwait", `import subprocess, sys, time
subprocess.Popen([sys.executable, "-I", "inter.py"]).wait()
time.sleep(600)
`)
}

// TestHelperWindowsParent is not a test: it is the app that the kill test below terminates. It starts the watchdog on its
// own pid, the way the app does, and waits to be killed. IWF_TEST_WIN_MODULE names the module it runs (sleeper by default).
func TestHelperWindowsParent(t *testing.T) {
	dir := os.Getenv("IWF_TEST_WIN_PARENT_DIR")
	if dir == "" {
		return
	}
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	module := os.Getenv("IWF_TEST_WIN_MODULE")
	if module == "" {
		module = "sleeper"
	}
	command := exec.Command(os.Getenv("IWF_TEST_PYTHON"), watchedArgs(script, module)...)
	command.Dir = dir
	command.Env = append(childEnv(), "IWF_TEST_PIDFILE="+filepath.Join(dir, "grandchild.pid"))
	require.NoError(t, command.Start())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "watchdog.pid"), []byte(strconv.Itoa(command.Process.Pid)), 0o600))
	time.Sleep(time.Hour)
}

// The grandchild outlives its parent here, which Windows does not reparent: the watchdog cannot find it through the tree of
// processes, so the job that holds everything it started has to end it.
func TestWindowsWatchdogEndsAGrandchildWhoseParentExited(t *testing.T) {
	python := windowsPython(t)
	dir := t.TempDir()
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	writeOrphanModules(t, dir)
	pidFile := filepath.Join(dir, "grandchild.pid")
	command := exec.Command(python, watchedArgs(script, "orphanfinish")...)
	command.Dir = dir
	command.Env = append(childEnv(), "IWF_TEST_PIDFILE="+pidFile)

	require.NoError(t, command.Run(), "the watchdog exits with the module's code")
	grandchild := waitForPid(t, pidFile)
	t.Cleanup(func() { terminatePid(grandchild) })

	assert.Eventually(t, func() bool { return windowsGone(grandchild) }, 10*time.Second, 20*time.Millisecond,
		"the grandchild does not outlive the watchdog when its parent has exited")
}

func TestWindowsWatchdogEndsAGrandchildWhoseParentExitedWhenTheAppIsKilled(t *testing.T) {
	python := windowsPython(t)
	dir := t.TempDir()
	writeOrphanModules(t, dir)
	binary, err := os.Executable()
	require.NoError(t, err)
	app := exec.Command(binary, "-test.run=^TestHelperWindowsParent$")
	app.Env = append(os.Environ(), "IWF_TEST_WIN_PARENT_DIR="+dir, "IWF_TEST_PYTHON="+python, "IWF_TEST_WIN_MODULE=orphanwait")
	require.NoError(t, app.Start())
	appDone := make(chan struct{})
	go func() {
		_ = app.Wait()
		close(appDone)
	}()
	t.Cleanup(func() { _ = app.Process.Kill() })

	grandchild := waitForPid(t, filepath.Join(dir, "grandchild.pid"))
	watchdog := waitForPid(t, filepath.Join(dir, "watchdog.pid"))
	t.Cleanup(func() {
		terminatePid(grandchild)
		terminatePid(watchdog)
	})
	require.Never(t, func() bool { return windowsGone(watchdog) || windowsGone(grandchild) }, 3*time.Second, 50*time.Millisecond,
		"the watchdog and the orphan run while the app does")
	require.NoError(t, app.Process.Kill())
	select {
	case <-appDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the app did not die")
	}

	assert.Eventually(t, func() bool { return windowsGone(grandchild) }, 15*time.Second, 20*time.Millisecond,
		"the orphan does not outlive the killed app")
}

func TestWindowsWatchdogEndsItsTreeWhenTheAppIsKilled(t *testing.T) {
	python := windowsPython(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	writeModuleFile(t, dir, "sleeper", fmt.Sprintf(`import subprocess, sys, time
grandchild = subprocess.Popen([sys.executable, "-I", "-c", "import time; time.sleep(600)"])
open(%q, "w").write(str(grandchild.pid))
time.sleep(600)
`, pidFile))
	binary, err := os.Executable()
	require.NoError(t, err)
	app := exec.Command(binary, "-test.run=^TestHelperWindowsParent$")
	app.Env = append(os.Environ(), "IWF_TEST_WIN_PARENT_DIR="+dir, "IWF_TEST_PYTHON="+python)
	require.NoError(t, app.Start())
	appDone := make(chan struct{})
	go func() {
		_ = app.Wait()
		close(appDone)
	}()
	t.Cleanup(func() { _ = app.Process.Kill() })

	grandchild := waitForPid(t, pidFile)
	watchdog := waitForPid(t, filepath.Join(dir, "watchdog.pid"))
	t.Cleanup(func() {
		terminatePid(grandchild)
		terminatePid(watchdog)
	})
	// A watchdog that ends on its own would end its tree too, so the app-kill test alone cannot tell the two apart: both must
	// still run for a while after the app is started.
	require.Never(t, func() bool { return windowsGone(watchdog) || windowsGone(grandchild) }, 3*time.Second, 50*time.Millisecond,
		"the watchdog and its grandchild run while the app does")
	require.NoError(t, app.Process.Kill())
	select {
	case <-appDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the app did not die")
	}

	assert.Eventually(t, func() bool { return windowsGone(watchdog) }, 15*time.Second, 20*time.Millisecond,
		"the watchdog ends with its app")
	assert.Eventually(t, func() bool { return windowsGone(grandchild) }, 15*time.Second, 20*time.Millisecond,
		"the grandchild does not outlive the killed app")
}

func TestWindowsWatchdogMakesTheVenvWithScriptsPython(t *testing.T) {
	python := windowsPython(t)
	dir := t.TempDir()
	script, err := writeWatchdog(dir)
	require.NoError(t, err)
	venv := filepath.Join(dir, "venv")
	command := exec.Command(python, watchedArgs(script, "venv", venv)...)
	command.Dir = dir
	command.Env = childEnv()
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))

	assert.FileExists(t, venvPythonPath("windows", venv), "the venv's python is in Scripts")
}
