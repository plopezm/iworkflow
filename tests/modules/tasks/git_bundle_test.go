package tasks_test

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
)

// cloneRepo clones origin into a fresh temporary folder and returns it. The clone gets an identity so it can commit.
func cloneRepo(t *testing.T, origin string) string {
	t.Helper()
	parent := realDir(t, t.TempDir())
	gitCmd(t, parent, "clone", "-q", origin, "clone")
	clone := filepath.Join(parent, "clone")
	gitCmd(t, clone, "config", "user.email", "test@example.com")
	gitCmd(t, clone, "config", "user.name", "Test")
	gitCmd(t, clone, "config", "commit.gpgsign", "false")
	return clone
}

// commitFile writes name in repo, commits it and returns the new commit.
func commitFile(t *testing.T, repo string, name string, content string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644))
	gitCmd(t, repo, "add", name)
	gitCmd(t, repo, "commit", "-q", "-m", "add "+name)
	return gitCmd(t, repo, "rev-parse", "HEAD")
}

// bundleHeads lists the refs of a bundle by commit: sha -> ref name.
func bundleHeads(t *testing.T, bundle string) map[string]string {
	t.Helper()
	heads := make(map[string]string)
	scratch := realDir(t, t.TempDir())
	gitCmd(t, scratch, "init", "-q")
	for _, line := range strings.Split(gitCmd(t, scratch, "bundle", "list-heads", bundle), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			heads[fields[0]] = fields[1]
		}
	}
	return heads
}

// fetchFromBundle fetches ref out of bundle into a new empty repository and returns that repository and the error.
func fetchFromBundle(t *testing.T, bundle string, ref string) (string, error) {
	t.Helper()
	empty := realDir(t, t.TempDir())
	gitCmd(t, empty, "init", "-q")
	_, err := gitRunExit(t, empty, "fetch", "-q", bundle, ref+":refs/bundled/tip")
	return empty, err
}

// newBundler returns the adapter that builds the bundles and a folder the caller owns for them.
func newBundler(t *testing.T) (*git.WorktreeAdapter, string) {
	t.Helper()
	adapter, _ := newAdapter(t)
	return adapter, realDir(t, t.TempDir())
}

func TestBundleOriginBaseBundlesTheFetchedRemoteTip(t *testing.T) {
	origin := newGitRepository(t)
	master := cloneRepo(t, origin)
	// The remote moves on after the clone: the master's origin/main is stale until the bundle refreshes it.
	newTip := commitFile(t, origin, "next.txt", "remote work\n")
	adapter, dir := newBundler(t)

	got, err := adapter.BundleBase(bg(), master, "origin/main", nil, dir)

	require.NoError(t, err)
	require.Equal(t, newTip, got.Tip)
	require.Equal(t, outbound.BaseOrigin, got.Kind)
	require.Equal(t, dir, filepath.Dir(got.Path))
	ref, ok := bundleHeads(t, got.Path)[newTip]
	require.True(t, ok, "the bundle must carry the fetched tip")
	_, err = fetchFromBundle(t, got.Path, ref)
	require.NoError(t, err, "a full bundle must be usable in an empty repository")
}

func TestBundleLocalBaseIncludesTheUnpushedCommit(t *testing.T) {
	origin := newGitRepository(t)
	master := cloneRepo(t, origin)
	gitCmd(t, master, "checkout", "-q", "-b", "develop")
	commitFile(t, master, "pushed.txt", "already pushed\n")
	unpushed := commitFile(t, master, "local.txt", "not pushed yet\n")
	adapter, dir := newBundler(t)

	got, err := adapter.BundleBase(bg(), master, "develop", nil, dir)

	require.NoError(t, err)
	require.Equal(t, unpushed, got.Tip)
	require.Equal(t, outbound.BaseLocal, got.Kind)
	ref, ok := bundleHeads(t, got.Path)[unpushed]
	require.True(t, ok, "the unpushed commit must travel with the bundle")
	_, err = fetchFromBundle(t, got.Path, ref)
	require.NoError(t, err)
}

func TestBundleNeverCarriesTheDirtyTree(t *testing.T) {
	repo := newGitRepository(t)
	tip := gitCmd(t, repo, "rev-parse", "HEAD")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), []byte("uncommitted edit\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "scratch.txt"), []byte("untracked secret\n"), 0o644))
	dirtyBlob := gitCmd(t, repo, "hash-object", "README.md")
	untrackedBlob := gitCmd(t, repo, "hash-object", "scratch.txt")
	adapter, dir := newBundler(t)

	got, err := adapter.BundleBase(bg(), repo, "main", nil, dir)

	require.NoError(t, err)
	require.Equal(t, tip, got.Tip, "the tip is the last commit, not the working tree")
	ref := bundleHeads(t, got.Path)[tip]
	received, err := fetchFromBundle(t, got.Path, ref)
	require.NoError(t, err)
	_, err = gitRunExit(t, received, "cat-file", "-e", dirtyBlob)
	require.Error(t, err, "uncommitted content must not travel")
	_, err = gitRunExit(t, received, "cat-file", "-e", untrackedBlob)
	require.Error(t, err, "untracked content must not travel")
}

// randomBytes returns n bytes that compression cannot shrink, so the size of a bundle reflects its content.
func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	buf := make([]byte, n)
	_, err := rand.Read(buf)
	require.NoError(t, err)
	return buf
}

func TestBundleIncrementalCarriesOnlyWhatTheNodeLacks(t *testing.T) {
	repo := newGitRepository(t)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "big.bin"), randomBytes(t, 256*1024), 0o644))
	gitCmd(t, repo, "add", "big.bin")
	gitCmd(t, repo, "commit", "-q", "-m", "big")
	known := gitCmd(t, repo, "rev-parse", "HEAD")
	newTip := commitFile(t, repo, "small.txt", "small change\n")
	adapter, _ := newAdapter(t)
	fullDir := realDir(t, t.TempDir())
	incDir := realDir(t, t.TempDir())

	full, err := adapter.BundleBase(bg(), repo, "main", nil, fullDir)
	require.NoError(t, err)
	incremental, err := adapter.BundleBase(bg(), repo, "main", []string{known}, incDir)

	require.NoError(t, err)
	require.Equal(t, newTip, incremental.Tip)
	fullInfo, err := os.Stat(full.Path)
	require.NoError(t, err)
	incInfo, err := os.Stat(incremental.Path)
	require.NoError(t, err)
	require.Less(t, incInfo.Size(), fullInfo.Size()/2, "the incremental bundle must not repeat the known history")

	// The known commit is a prerequisite: the master, which has it, can verify the bundle.
	gitCmd(t, repo, "bundle", "verify", incremental.Path)
	// A node that lacks the prerequisite cannot use it, which proves the bundle depends on it instead of containing it.
	empty := realDir(t, t.TempDir())
	gitCmd(t, empty, "init", "-q")
	_, err = gitRunExit(t, empty, "bundle", "verify", incremental.Path)
	require.Error(t, err, "an empty repository must not verify an incremental bundle")
}

func TestBundleIgnoresKnownTipsTheMasterLacksAndRejectsOptions(t *testing.T) {
	repo := newGitRepository(t)
	tip := gitCmd(t, repo, "rev-parse", "HEAD")
	adapter, _ := newAdapter(t)

	// A tip the master does not have cannot be a prerequisite, so the bundle is full and still usable.
	unknown := "0123456789abcdef0123456789abcdef01234567"
	got, err := adapter.BundleBase(bg(), repo, "main", []string{unknown}, realDir(t, t.TempDir()))
	require.NoError(t, err)
	_, err = fetchFromBundle(t, got.Path, bundleHeads(t, got.Path)[tip])
	require.NoError(t, err)

	// A value that git would read as an option is refused before git runs.
	_, err = adapter.BundleBase(bg(), repo, "main", []string{"--all"}, realDir(t, t.TempDir()))
	require.Error(t, err)
}

func TestBundleUnknownBaseReturnsTheTypedErrorAndWritesNothing(t *testing.T) {
	repo := newGitRepository(t)
	adapter, _ := newAdapter(t)
	for _, base := range []string{"develop", "origin/nope"} {
		dir := realDir(t, t.TempDir())

		_, err := adapter.BundleBase(bg(), repo, base, nil, dir)

		require.ErrorIs(t, err, outbound.ErrNodeBaseMissing, base)
		entries, readErr := os.ReadDir(dir)
		require.NoError(t, readErr)
		require.Empty(t, entries, base)
	}
}

func TestBundleOriginBaseMissingAfterRefreshIsTypedError(t *testing.T) {
	origin := newGitRepository(t)
	master := cloneRepo(t, origin)
	adapter, _ := newAdapter(t)

	// The remote has no branch "gone": the refresh cannot create it, so the base does not exist.
	_, err := adapter.BundleBase(bg(), master, "origin/gone", nil, realDir(t, t.TempDir()))

	require.ErrorIs(t, err, outbound.ErrNodeBaseMissing)
}

// An origin that cannot be reached is a refresh failure of the base, not a base that does not exist: the operator is told
// to try again, and nothing is written.
func TestBundleOriginUnreachableIsARefreshFailureNotAMissingBase(t *testing.T) {
	origin := newGitRepository(t)
	master := cloneRepo(t, origin)
	gitCmd(t, master, "remote", "set-url", "origin", filepath.Join(realDir(t, t.TempDir()), "gone.git"))
	adapter, _ := newAdapter(t)
	dir := realDir(t, t.TempDir())

	_, err := adapter.BundleBase(bg(), master, "origin/main", nil, dir)

	require.ErrorIs(t, err, werrors.NodeBaseRefreshFailed("origin/main"))
	require.NotErrorIs(t, err, outbound.ErrNodeBaseMissing)
	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	require.Empty(t, entries)
}

func TestBundleEmptyWhenTheNodeHasTheTipReturnsTypedError(t *testing.T) {
	repo := newGitRepository(t)
	tip := gitCmd(t, repo, "rev-parse", "HEAD")
	adapter, _ := newAdapter(t)
	dir := realDir(t, t.TempDir())

	_, err := adapter.BundleBase(bg(), repo, "main", []string{tip}, dir)

	require.ErrorIs(t, err, outbound.ErrNodeBundleEmpty)
	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	require.Empty(t, entries)
}

// TestCreateStillStartsFromTheFetchedRemoteBase is the preservation check: Create keeps refreshing a remote base
// before it checks out, exactly as before the bundle builder existed.
func TestCreateStillStartsFromTheFetchedRemoteBase(t *testing.T) {
	origin := newGitRepository(t)
	master := cloneRepo(t, origin)
	newTip := commitFile(t, origin, "next.txt", "remote work\n")
	adapter, root := newAdapter(t)
	worktree := filepath.Join(root, "ws", "task")

	require.NoError(t, adapter.Create(bg(), master, "origin/main", taskBranch, worktree))

	require.Equal(t, newTip, gitCmd(t, worktree, "rev-parse", "HEAD"))
}
