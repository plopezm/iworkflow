package irelay

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hangingGit makes every git command run in the folder named by IRELAY_TEST_HANG_DIR sleep for a long time, and runs
// every other command with the real git. It is a shell script placed first on PATH, so it is Unix-only.
func hangingGit(t *testing.T, hungCache string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the hanging git is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ -n \"$IRELAY_TEST_HANG_DIR\" ] && [ \"$(pwd -P)\" = \"$IRELAY_TEST_HANG_DIR\" ]; then\n" +
		"  exec sleep 30\n" +
		"fi\n" +
		"exec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700)) //nolint:gosec // the test's own executable script
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IRELAY_TEST_HANG_DIR", hungCache)
}

// TestGitHungCommandOnOneRepoDoesNotBlockAnother pins the per-repo locking and the per-command timeout: a git command
// that hangs in one cache is cut at the timeout, and the other repo keeps working while it hangs.
func TestGitHungCommandOnOneRepoDoesNotBlockAnother(t *testing.T) {
	limits := DefaultLimits()
	limits.GitTimeout = 2 * time.Second
	node := startGitNodeWith(t, limits)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	bundle := bundleOf(t, master, "refs/heads/main")
	_, err := node.upload("hung", "refs/heads/main", bundle)
	require.NoError(t, err)
	_, err = node.upload("fine", "refs/heads/main", bundle)
	require.NoError(t, err)
	hangingGit(t, node.cache("hung"))

	hung := make(chan error, 1)
	go func() {
		_, err := node.create("hung", "iwf/hung-1", "worktrees/demo/hung")
		hung <- err
	}()
	_, err = node.create("fine", "iwf/fine-1", "worktrees/demo/fine")

	require.NoError(t, err, "the other repo proceeds while the hung one waits")
	select {
	case err := <-hung:
		t.Fatalf("the hung repo answered before the other repo finished: %v", err)
	default:
	}
	select {
	case err := <-hung:
		requireRefusal(t, err, http.StatusGatewayTimeout, relayproto.CodeGitTimeout)
	case <-time.After(20 * time.Second):
		t.Fatal("the hung git command was not cut at its timeout")
	}
	assert.NoDirExists(t, node.worktree("worktrees/demo/hung"), "a timed-out create leaves no folder")
}

// TestRepoLocksLeaveOtherKeysAndHonorCancellation pins the lock itself: a waiter that its request cancels gives up
// instead of queueing, and a held key never blocks a different one.
func TestRepoLocksLeaveOtherKeysAndHonorCancellation(t *testing.T) {
	var locks repoLocks
	release, err := locks.acquire(context.Background(), "held")
	require.NoError(t, err)

	other, err := locks.acquire(context.Background(), "other")
	require.NoError(t, err, "a different key does not wait for the held one")
	other()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = locks.acquire(ctx, "held")
	require.ErrorIs(t, err, context.DeadlineExceeded, "a cancelled wait returns instead of queueing")

	release()
	again, err := locks.acquire(context.Background(), "held")
	require.NoError(t, err, "the key is free once its holder releases it")
	again()
	assert.Empty(t, locks.entries, "an idle key is forgotten")
}
