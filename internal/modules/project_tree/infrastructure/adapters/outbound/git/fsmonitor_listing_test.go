package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// fsmonitorRepo makes a repository whose core.fsmonitor hook appends to a log every time git calls it, and one untracked
// file, so that a listing of the untracked files reaches the monitor. It returns the root and the log path.
func fsmonitorRepo(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fsmonitor hook is a shell script")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "fsmonitor.log")
	hook := filepath.Join(t.TempDir(), "fsmonitor.sh")
	script := "#!/bin/sh\necho called >> '" + logPath + "'\nexit 0\n"
	if err := os.WriteFile(hook, []byte(script), 0o700); err != nil { //nolint:gosec // a test hook must be executable
		t.Fatalf("write the hook: %v", err)
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "tracked.txt")
	run("-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "init")
	if err := os.WriteFile(filepath.Join(root, "untracked.txt"), []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("config", "core.fsmonitor", hook)
	return root, logPath
}

// assertNoMonitorCall fails when git ran the fsmonitor hook: a listing must never start the monitor of the repository.
func assertNoMonitorCall(t *testing.T, logPath string) {
	t.Helper()
	if _, err := os.Stat(logPath); err == nil {
		t.Fatalf("git ran the core.fsmonitor hook during the listing; it must be disabled for it")
	}
}

func TestListRepoFilesNeverRunsTheFsmonitor(t *testing.T) {
	root, logPath := fsmonitorRepo(t)
	files, err := listRepoFiles(t.Context(), root)
	if err != nil {
		t.Fatalf("list the repository: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("listed %v, want the tracked and the untracked file", files)
	}
	assertNoMonitorCall(t, logPath)
}
