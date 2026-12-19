package irelay

import (
	"net/http"
	"os"
	"path/filepath"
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
