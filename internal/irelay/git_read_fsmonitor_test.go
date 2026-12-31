package irelay

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestNodeFileListingNeverRunsTheFsmonitor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fsmonitor hook is a shell script")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	folder := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "fsmonitor.log")
	hook := filepath.Join(t.TempDir(), "fsmonitor.sh")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho called >> '"+logPath+"'\nexit 0\n"), 0o700); err != nil { //nolint:gosec // a test hook must be executable
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", folder}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(folder, "untracked.txt"), []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("config", "core.fsmonitor", hook)
	h := NewGitHandler(Roots{}, Limits{GitTimeout: 30 * time.Second}, slog.Default())
	files, err := h.listFiles(t.Context(), folder)
	if err != nil {
		t.Fatalf("list the folder: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("listed %v, want the untracked file", files)
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Fatal("git ran the core.fsmonitor hook during the node listing; it must be disabled for it")
	}
}
