package irelay

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGitExistsReportsOnlyRegisteredWorktrees pins what "exists" means: a worktree that the node cache registers. A
// folder that merely holds a .git entry, such as a plain clone, is not a worktree of the node.
func TestGitExistsReportsOnlyRegisteredWorktrees(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", "iwf/seen-1", "worktrees/demo/seen")
	require.NoError(t, err)
	gitRun(t, node.root, "clone", "-q", node.cache("proj"), node.worktree("worktrees/demo/clone"))
	require.NoError(t, os.MkdirAll(node.worktree("worktrees/demo/plain"), 0o750))
	_, err = node.create("proj", "iwf/gone-1", "worktrees/demo/gone")
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(node.worktree("worktrees/demo/gone")), "the folder is removed by hand, the registration stays")

	tests := []struct {
		name string
		repo string
		path string
		want bool
	}{
		{name: "registered worktree", repo: "proj", path: "worktrees/demo/seen", want: true},
		{name: "plain clone with a .git folder", repo: "proj", path: "worktrees/demo/clone", want: false},
		{name: "plain folder", repo: "proj", path: "worktrees/demo/plain", want: false},
		{name: "registration whose folder is gone", repo: "proj", path: "worktrees/demo/gone", want: false},
		{name: "nothing at the path", repo: "proj", path: "worktrees/demo/none", want: false},
		{name: "repo key without a cache", repo: "never", path: "worktrees/demo/seen", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exists, err := node.exists(tt.repo, tt.path)

			require.NoError(t, err)
			assert.Equal(t, tt.want, exists)
		})
	}
	t.Run("remove refuses the plain clone and keeps it", func(t *testing.T) {
		err := node.remove("proj", "worktrees/demo/clone", "iwf/clone-1")

		requireRefusal(t, err, http.StatusConflict, relayproto.CodeWorktreeRemoveRefused)
		assert.FileExists(t, filepath.Join(node.worktree("worktrees/demo/clone"), ".git", "HEAD"))
	})
}

// TestGitExistsWithoutARepoKeyFindsAnyWorktreeOfTheNodeCache pins the restart case: a master that kept nothing in
// memory asks by path alone, and the node answers from what is on disk. Only a folder whose .git entry points into the
// node cache is a worktree; a plain clone, a plain folder and a missing path are not.
func TestGitExistsWithoutARepoKeyFindsAnyWorktreeOfTheNodeCache(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", "iwf/seen-1", "worktrees/demo/seen")
	require.NoError(t, err)
	gitRun(t, node.root, "clone", "-q", node.cache("proj"), node.worktree("worktrees/demo/clone"))
	require.NoError(t, os.MkdirAll(node.worktree("worktrees/demo/plain"), 0o750))

	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "worktree of the cache", path: "worktrees/demo/seen", want: true},
		{name: "plain clone", path: "worktrees/demo/clone", want: false},
		{name: "plain folder", path: "worktrees/demo/plain", want: false},
		{name: "nothing at the path", path: "worktrees/demo/none", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exists, err := node.exists("", tt.path)

			require.NoError(t, err)
			assert.Equal(t, tt.want, exists)
		})
	}
}

// gitdirOf returns the gitdir a worktree folder's .git file names, as written.
func gitdirOf(t *testing.T, folder string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(folder, ".git"))
	require.NoError(t, err)
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	require.True(t, ok, "the .git file names a gitdir")
	return strings.TrimSpace(gitdir)
}

// (i) A worktree whose .git file names its gitdir relative to the worktree folder is still the node's worktree. Git
// reads that form too, so the answer must not depend on how the path was written.
func TestGitExistsAcceptsARelativeGitdir(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", "iwf/rel-1", "worktrees/demo/rel")
	require.NoError(t, err)
	folder := node.worktree("worktrees/demo/rel")
	absolute := gitdirOf(t, folder)
	require.True(t, filepath.IsAbs(absolute), "git writes the absolute form first: %s", absolute)
	relative, err := filepath.Rel(folder, absolute)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".git"), []byte("gitdir: "+filepath.ToSlash(relative)+"\n"), 0o600))

	exists, err := node.exists("", "worktrees/demo/rel")

	require.NoError(t, err)
	assert.True(t, exists)
}

// (i) A cache reached through a symbolic link is still the node cache: the worktree is found whichever way the cache path
// is written.
func TestGitExistsFollowsASymlinkedCache(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", "iwf/link-1", "worktrees/demo/link")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(node.worktree("store"), 0o750))
	require.NoError(t, os.Rename(node.worktree("relay-cache"), node.worktree("store/cache")))
	require.NoError(t, os.Symlink("store/cache", node.worktree("relay-cache")))

	exists, err := node.exists("", "worktrees/demo/link")

	require.NoError(t, err)
	assert.True(t, exists, "the worktree's gitdir reaches the cache through the link")
}

// (i) A worktree of a different repository is refused, even when that repository sits inside the roots: only a registration
// of the node cache is a worktree of the node.
func TestGitExistsRefusesAWorktreeOfAnotherRepository(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", "iwf/own-1", "worktrees/demo/own")
	require.NoError(t, err)
	other := node.worktree("ws/other")
	require.NoError(t, os.MkdirAll(other, 0o750))
	gitRun(t, other, "init", "-q", "-b", "main")
	commitFile(t, other, "b.txt", "2")
	gitRun(t, other, "worktree", "add", "-q", "-b", "iwf/foreign-1", node.worktree("worktrees/demo/foreign"))

	own, err := node.exists("", "worktrees/demo/own")
	require.NoError(t, err)
	assert.True(t, own, "the node's own worktree is found, so the refusal below is not a broken check")

	foreign, err := node.exists("", "worktrees/demo/foreign")
	require.NoError(t, err)
	assert.False(t, foreign)
}
