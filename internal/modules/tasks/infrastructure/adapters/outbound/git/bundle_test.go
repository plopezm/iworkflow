package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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
