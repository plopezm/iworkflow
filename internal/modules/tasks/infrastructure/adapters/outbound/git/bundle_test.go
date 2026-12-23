package git

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// isolatedRepo creates a repository on main with one commit, outside the worktree, without the user's git config.
func isolatedRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	runGitIn(t, dir, "init", "-q", "-b", "main")
	runGitIn(t, dir, "config", "user.email", "test@example.com")
	runGitIn(t, dir, "config", "user.name", "Test")
	runGitIn(t, dir, "config", "commit.gpgsign", "false")
	commitIn(t, dir, "README.md", "hola\n")
	return dir
}

// runGitIn runs git in dir and returns its trimmed output; it fails the test on a non-zero exit.
func runGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	require.NoError(t, err, "git %s", strings.Join(args, " "))
	return strings.TrimSpace(string(out))
}

// commitIn writes name in dir, commits it and returns the new HEAD.
func commitIn(t *testing.T, dir string, name string, content string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	runGitIn(t, dir, "add", name)
	runGitIn(t, dir, "commit", "-q", "-m", "add "+name)
	return runGitIn(t, dir, "rev-parse", "HEAD")
}

// listHeads returns the heads of a bundle as sha -> ref name.
func listHeads(t *testing.T, repo string, bundle string) map[string]string {
	t.Helper()
	heads := make(map[string]string)
	for _, line := range strings.Split(runGitIn(t, repo, "bundle", "list-heads", bundle), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			heads[fields[0]] = fields[1]
		}
	}
	return heads
}

// installBundleShim puts a git wrapper first on PATH. The wrapper runs the real git, except that `bundle create`
// writes a partial file, marks that it started and sleeps, so a test can stop git while it is writing. It returns
// the marker path.
func installBundleShim(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the git wrapper is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	script := "#!/bin/sh\n" +
		"if [ \"$3\" = bundle ] && [ \"$4\" = create ]; then\n" +
		"  printf partial > \"$5\"\n" +
		"  : > '" + started + "'\n" +
		"  sleep 30\n" +
		"fi\n" +
		"exec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0o755))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return started
}

// waitForFile reports whether path appears within a few seconds.
func waitForFile(path string) bool {
	for range 2000 {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestBundleTimeoutLeavesNoPartialBundle(t *testing.T) {
	repo := isolatedRepo(t)
	started := installBundleShim(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	dir := t.TempDir()

	_, err = adapter.bundleBase(context.Background(), repo, "main", nil, dir, bundleOptions{timeout: 500 * time.Millisecond})

	require.Error(t, err)
	require.FileExists(t, started, "the partial bundle must have been written before git was stopped")
	require.NoFileExists(t, filepath.Join(dir, bundleFile), "a timed out bundle must not be left behind")
	require.Empty(t, runGitIn(t, repo, "for-each-ref", pinRefPrefix), "the temporary ref must be removed")
}

func TestBundleCancelLeavesNoPartialBundle(t *testing.T) {
	repo := isolatedRepo(t)
	started := installBundleShim(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		if waitForFile(started) {
			cancel()
		}
	}()

	_, err = adapter.bundleBase(ctx, repo, "main", nil, dir, bundleOptions{timeout: bundleTimeout})

	require.Error(t, err)
	require.FileExists(t, started, "the partial bundle must have been written before the cancel")
	require.NoFileExists(t, filepath.Join(dir, bundleFile), "a cancelled bundle must not be left behind")
	require.Empty(t, runGitIn(t, repo, "for-each-ref", pinRefPrefix), "the temporary ref must be removed")
}

func TestBundleKeepsTheResolvedTipWhenTheBaseMoves(t *testing.T) {
	repo := isolatedRepo(t)
	resolved := runGitIn(t, repo, "rev-parse", "HEAD")
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	// The base moves after it was resolved and before the bundle is written.
	opts := bundleOptions{
		timeout: bundleTimeout,
		afterResolve: func() {
			commitIn(t, repo, "moved.txt", "the base moved on\n")
		},
	}

	got, err := adapter.bundleBase(context.Background(), repo, "main", nil, t.TempDir(), opts)

	require.NoError(t, err)
	require.Equal(t, resolved, got.Tip)
	heads := listHeads(t, repo, got.Path)
	ref, ok := heads[resolved]
	require.True(t, ok, "the bundle must deliver the returned Tip, got heads %v", heads)
	require.NotEmpty(t, ref)
	require.Equal(t, outbound.BaseLocal, got.Kind)
}

func TestVerifyBundleTipRejectsABundleWithAnotherHead(t *testing.T) {
	repo := isolatedRepo(t)
	first := runGitIn(t, repo, "rev-parse", "HEAD")
	second := commitIn(t, repo, "second.txt", "second\n")
	bundle := filepath.Join(t.TempDir(), bundleFile)
	runGitIn(t, repo, "bundle", "create", bundle, "main")

	require.NoError(t, verifyBundleTip(context.Background(), repo, bundle, second))

	err := verifyBundleTip(context.Background(), repo, bundle, first)
	require.ErrorIs(t, err, outbound.ErrNodeBundleTipMismatch)
}

// A crash between pinning and releasing leaves a pin ref behind: the next build sweeps the stale ones and keeps a pin
// that a build in progress may still be using.
func TestBundleSweepsStalePinRefsButKeepsFreshOnes(t *testing.T) {
	repo := isolatedRepo(t)
	head := runGitIn(t, repo, "rev-parse", "HEAD")
	stale := pinRefPrefix + "1000000000-aaaa"
	legacy := pinRefPrefix + "deadbeefdeadbeef"
	fresh := pinRefPrefix + strconv.FormatInt(time.Now().Unix(), 10) + "-bbbb"
	for _, ref := range []string{stale, legacy, fresh} {
		runGitIn(t, repo, "update-ref", ref, head)
	}
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)

	_, err = adapter.BundleBase(context.Background(), repo, "main", nil, t.TempDir())

	require.NoError(t, err)
	remaining := runGitIn(t, repo, "for-each-ref", "--format=%(refname)", pinRefPrefix)
	require.Equal(t, fresh, strings.TrimSpace(remaining))
}

// originFixture returns a master repository on main whose remote origin is a bare repository holding the same main. The
// master's origin/main is up to date when it returns.
func originFixture(t *testing.T) (string, string) {
	t.Helper()
	master := isolatedRepo(t)
	origin, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	runGitIn(t, origin, "init", "--bare", "-q", "-b", "main")
	runGitIn(t, master, "remote", "add", "origin", origin)
	runGitIn(t, master, "push", "-q", "origin", "main")
	return master, origin
}

// remoteClone clones origin into a new folder with an identity, so a test can move the remote without touching the master
// repository under test.
func remoteClone(t *testing.T, origin string) string {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	runGitIn(t, parent, "clone", "-q", origin, "remote")
	clone := filepath.Join(parent, "remote")
	runGitIn(t, clone, "config", "user.email", "test@example.com")
	runGitIn(t, clone, "config", "user.name", "Test")
	runGitIn(t, clone, "config", "commit.gpgsign", "false")
	return clone
}

// installFetchShim puts a git wrapper first on PATH that stops at `fetch`: it marks that it started and sleeps, so a test
// can let the fetch run out of its time. Every other command runs the real git. It returns the marker path.
func installFetchShim(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the git wrapper is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	script := "#!/bin/sh\n" +
		"if [ \"$3\" = fetch ]; then\n" +
		"  : > '" + started + "'\n" +
		"  sleep 30\n" +
		"fi\n" +
		"exec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0o755))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return started
}

// The refresh of a remote-tracking base fetches only that branch and moves its remote-tracking ref; the other branches of
// the remote stay where they were.
func TestBundleRefreshFetchesOnlyTheBaseBranchIntoItsRemoteTrackingRef(t *testing.T) {
	master, origin := originFixture(t)
	remote := remoteClone(t, origin)
	runGitIn(t, remote, "push", "-q", "origin", "main:refs/heads/side")
	newTip := commitIn(t, remote, "next.txt", "remote work\n")
	runGitIn(t, remote, "push", "-q", "origin", "main")
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)

	got, err := adapter.BundleBase(context.Background(), master, "origin/main", nil, t.TempDir())

	require.NoError(t, err)
	require.Equal(t, newTip, got.Tip)
	require.Equal(t, newTip, runGitIn(t, master, "rev-parse", "refs/remotes/origin/main"))
	require.Empty(t, runGitIn(t, master, "for-each-ref", "--format=%(refname)", "refs/remotes/origin/side"),
		"a base refresh must not fetch the other branches of the remote")
}

// A branch the remote really lacks is a missing base, whether or not a stale remote-tracking copy of it is left here.
// A stale copy is never used in its place: the base is missing, not found through the copy.
func TestBundleRefreshMapsABranchTheRemoteLacksToMissingBase(t *testing.T) {
	master, origin := originFixture(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)

	t.Run("never existed", func(t *testing.T) {
		_, err := adapter.bundleBase(context.Background(), master, "origin/feature", nil, t.TempDir(), bundleOptions{timeout: bundleTimeout})

		require.ErrorIs(t, err, outbound.ErrNodeBaseMissing)
		require.NotErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/feature"))
	})

	t.Run("deleted on the remote, stale copy kept here", func(t *testing.T) {
		remote := remoteClone(t, origin)
		runGitIn(t, remote, "push", "-q", "origin", "main:refs/heads/feature")
		runGitIn(t, master, "fetch", "-q", "origin", "feature")
		runGitIn(t, master, "rev-parse", "--verify", "-q", "refs/remotes/origin/feature")
		runGitIn(t, origin, "update-ref", "-d", "refs/heads/feature")

		_, err := adapter.bundleBase(context.Background(), master, "origin/feature", nil, t.TempDir(), bundleOptions{timeout: bundleTimeout})

		require.ErrorIs(t, err, outbound.ErrNodeBaseMissing)
		require.NotErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/feature"))
	})
}

// An origin that cannot be reached (gone, or a folder that is not a repository) is a refresh failure, not a missing base.
// With the remote-tracking copy kept, the refresh still fails and the stale copy is not bundled in its place: a failed
// refresh never falls back to the copy here. Nothing is written when the refresh fails.
func TestBundleUnreachableRemoteIsARefreshFailureNotAMissingBase(t *testing.T) {
	remotes := map[string]func(t *testing.T) string{
		"remote path gone": func(t *testing.T) string {
			return filepath.Join(t.TempDir(), "gone.git")
		},
		"remote folder is not a repository": func(t *testing.T) string {
			return t.TempDir()
		},
	}
	for name, remoteURL := range remotes {
		for _, keepStaleCopy := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				master, _ := originFixture(t)
				runGitIn(t, master, "remote", "set-url", "origin", remoteURL(t))
				if !keepStaleCopy {
					runGitIn(t, master, "update-ref", "-d", "refs/remotes/origin/main")
				}
				adapter, err := NewWorktreeAdapter(t.TempDir())
				require.NoError(t, err)
				dir := t.TempDir()

				_, err = adapter.BundleBase(context.Background(), master, "origin/main", nil, dir)

				require.ErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/main"))
				require.NotErrorIs(t, err, outbound.ErrNodeBaseMissing)
				require.NoFileExists(t, filepath.Join(dir, bundleFile))
			})
		}
	}
}

// A fetch that runs out of its time is a refresh failure: the timeout is a transient failure of the remote, not a missing
// base, and the bundle is not written.
func TestBundleRefreshTimeoutIsARefreshFailure(t *testing.T) {
	master, _ := originFixture(t)
	started := installFetchShim(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	dir := t.TempDir()

	_, err = adapter.bundleBase(context.Background(), master, "origin/main", nil, dir, bundleOptions{
		timeout:      bundleTimeout,
		fetchTimeout: 300 * time.Millisecond,
	})

	require.FileExists(t, started, "the fetch must have started before it ran out of time")
	require.ErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/main"))
	require.NotErrorIs(t, err, outbound.ErrNodeBaseMissing)
	require.NoFileExists(t, filepath.Join(dir, bundleFile))
}

// installRemoteErrorShim puts a git wrapper first on PATH that makes `fetch` and `ls-remote` fail the way a remote does: they
// print the text in IWF_TEST_REMOTE_STDERR and exit 128. Every other command runs the real git.
func installRemoteErrorShim(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the git wrapper is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$3\" = fetch ] || [ \"$3\" = ls-remote ]; then\n" +
		"  printf '%s\\n' \"$IWF_TEST_REMOTE_STDERR\" >&2\n" +
		"  exit 128\n" +
		"fi\n" +
		"exec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0o755))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// installSlowRemoteShim puts a git wrapper first on PATH whose `fetch` fails after 1.2 seconds, and whose `ls-remote` never
// answers. Every other command runs the real git.
func installSlowRemoteShim(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the git wrapper is a shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$3\" = fetch ]; then\n" +
		"  sleep 1.2\n" +
		"  exit 1\n" +
		"fi\n" +
		"if [ \"$3\" = ls-remote ]; then\n" +
		"  exec sleep 60\n" +
		"fi\n" +
		"exec '" + realGit + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0o755))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// captureLogs makes the default logger write every record, of every level, into the returned buffer until the test ends.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

// A remote that fails with a credentialed URL in its message (git prints the URL it could not reach) must not leak the
// credentials into the log or into the error of the refresh, and a refresh failure is still logged.
func TestBundleRefreshFailureNeverLogsOrReturnsRemoteCredentials(t *testing.T) {
	master, _ := originFixture(t)
	const secret = "S3cretDeployToken"
	const querySecret = "QueryTokenValue42"
	remoteURL := "https://deploy:" + secret + "@git.example.test/team/repo.git?access_token=" + querySecret
	runGitIn(t, master, "remote", "set-url", "origin", remoteURL)
	t.Setenv("IWF_TEST_REMOTE_STDERR", "fatal: unable to access '"+remoteURL+"': Could not resolve host: git.example.test")
	installRemoteErrorShim(t)
	logs := captureLogs(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)

	_, err = adapter.BundleBase(context.Background(), master, "origin/main", nil, t.TempDir())

	require.ErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/main"))
	require.Contains(t, logs.String(), "could not refresh the base from its remote", "the refresh failure is still logged")
	for _, leaked := range []string{secret, querySecret} {
		require.NotContains(t, logs.String(), leaked, "the log must not carry the remote credentials")
		require.NotContains(t, err.Error(), leaked, "the error must not carry the remote credentials")
	}
}

// A failed fetch is classified by an ls-remote that runs in the time the fetch left: the refresh as a whole stays within one
// fetch bound, not two.
func TestBundleRefreshSharesOneDeadlineAcrossFetchAndClassification(t *testing.T) {
	master, _ := originFixture(t)
	installSlowRemoteShim(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	const bound = 1500 * time.Millisecond

	start := time.Now()
	_, err = adapter.bundleBase(context.Background(), master, "origin/main", nil, t.TempDir(), bundleOptions{
		timeout:      bundleTimeout,
		fetchTimeout: bound,
	})
	elapsed := time.Since(start)

	require.ErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/main"))
	require.Less(t, elapsed, bound+700*time.Millisecond, "the fetch and the ls-remote share one bound of %s, but the refresh took %s", bound, elapsed)
}
