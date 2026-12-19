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

// hangGuard bounds how long a test waits for a step a correct node reaches at once. The passing path never reaches it,
// so it only turns a regression that blocks forever into a failure. No assertion depends on how long anything took.
const hangGuard time.Duration = 30 * time.Second

// hangingGit makes every git command run in the folder named by IRELAY_TEST_HANG_DIR create the started file and then
// wait until the gate file exists. Every other command runs the real git. The gate is created in cleanup, so no shell
// outlives the test. It is a shell script placed first on PATH, so it is Unix-only.
func hangingGit(t *testing.T, hungCache string, started string, gate string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the hanging git is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ -n \"$IRELAY_TEST_HANG_DIR\" ] && [ \"$(pwd -P)\" = \"$IRELAY_TEST_HANG_DIR\" ]; then\n" +
		"  : > \"$IRELAY_TEST_STARTED\"\n" +
		"  while [ ! -e \"$IRELAY_TEST_GATE\" ]; do sleep 0.01; done\n" +
		"fi\n" +
		"exec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700)) //nolint:gosec // the test's own executable script
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IRELAY_TEST_HANG_DIR", hungCache)
	t.Setenv("IRELAY_TEST_STARTED", started)
	t.Setenv("IRELAY_TEST_GATE", gate)
	t.Cleanup(func() { _ = os.WriteFile(gate, nil, 0o600) }) //nolint:errcheck // releases the shell at the end of the test
}

// TestGitHungCommandOnOneRepoDoesNotBlockAnother pins the per-repo locking. While a git command holds one cache, a
// request on another cache completes; the held request answers only after its command is released. The order comes
// from the started file and the gate, not from the clock.
func TestGitHungCommandOnOneRepoDoesNotBlockAnother(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	bundle := bundleOf(t, master, "refs/heads/main")
	_, err := node.upload("hung", "refs/heads/main", bundle)
	require.NoError(t, err)
	_, err = node.upload("fine", "refs/heads/main", bundle)
	require.NoError(t, err)
	dir := t.TempDir()
	started, gate := filepath.Join(dir, "started"), filepath.Join(dir, "gate")
	hangingGit(t, node.cache("hung"), started, gate)

	hung := make(chan error, 1)
	go func() {
		_, err := node.create("hung", "iwf/hung-1", "worktrees/demo/hung")
		hung <- err
	}()
	require.Eventually(t, func() bool {
		_, err := os.Stat(started)
		return err == nil
	}, hangGuard, time.Millisecond, "the hung git command never started")

	fine := make(chan error, 1)
	go func() {
		_, err := node.create("fine", "iwf/fine-1", "worktrees/demo/fine")
		fine <- err
	}()
	select {
	case err := <-fine:
		require.NoError(t, err, "the other repo proceeds while the hung one waits")
	case <-time.After(hangGuard):
		t.Fatal("the other repo waited for the hung one")
	}
	select {
	case err := <-hung:
		t.Fatalf("the hung repo answered before its gate opened: %v", err)
	default:
	}

	require.NoError(t, os.WriteFile(gate, nil, 0o600))
	select {
	case err := <-hung:
		require.NoError(t, err, "once released, the hung request completes")
	case <-time.After(hangGuard):
		t.Fatal("the hung request did not complete after its gate opened")
	}
	assert.DirExists(t, node.worktree("worktrees/demo/hung"))
}

// TestGitCommandPastItsLimitAnswersGitTimeout pins the per-command bound without waiting for it: a limit that has
// already passed cuts the command before git runs, so the answer is git_timeout and nothing is created.
func TestGitCommandPastItsLimitAnswersGitTimeout(t *testing.T) {
	limits := DefaultLimits()
	limits.GitTimeout = time.Nanosecond
	node := startGitNodeWith(t, limits)
	cache := node.cache("proj")
	require.NoError(t, os.MkdirAll(filepath.Dir(cache), 0o750))
	gitRun(t, "", "init", "--bare", "--quiet", cache)

	_, err := node.create("proj", "iwf/demo-1", "worktrees/demo/x")

	requireRefusal(t, err, http.StatusGatewayTimeout, relayproto.CodeGitTimeout)
	assert.NoDirExists(t, node.worktree("worktrees/demo/x"), "a create cut by its limit leaves no folder")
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
