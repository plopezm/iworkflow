package tasks_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
)

// A multi-project task keeps one real worktree per repository inside a container folder. The container is not a
// repository and lives inside another one here, so a commit of one worktree must touch only that repository: the
// other worktree keeps its uncommitted change and the enclosing repository gets no commit.
func TestCommitAllInAContainerCommitsOnlyThatRepository(t *testing.T) {
	demoRepo := newGitRepository(t)
	apiRepo := newGitRepository(t)
	enclosing := newGitRepository(t)
	adapter, err := git.NewWorktreeAdapter(filepath.Join(enclosing, "worktrees"))
	require.NoError(t, err)
	container := adapter.WorktreePath("demo", "1234-feature")
	demoWorktree := filepath.Join(container, "demo-ws")
	apiWorktree := filepath.Join(container, "api-ws")
	require.NoError(t, adapter.Create(bg(), demoRepo, "main", taskBranch, demoWorktree))
	require.NoError(t, adapter.Create(bg(), apiRepo, "main", taskBranch, apiWorktree))
	_, err = os.Stat(filepath.Join(container, ".git"))
	require.ErrorIs(t, err, fs.ErrNotExist, "the container is not a repository")
	demoBase := gitCmd(t, demoWorktree, "rev-parse", "HEAD")
	apiBase := gitCmd(t, apiWorktree, "rev-parse", "HEAD")
	enclosingHead := gitCmd(t, enclosing, "rev-parse", "HEAD")
	require.NoError(t, os.WriteFile(filepath.Join(demoWorktree, "demo.txt"), []byte("demo\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(apiWorktree, "api.txt"), []byte("api\n"), 0o644))

	committed, err := adapter.CommitAll(bg(), demoWorktree, "pi: cambio demo")

	require.NoError(t, err)
	assert.True(t, committed)
	assert.Equal(t, "pi: cambio demo", gitCmd(t, demoWorktree, "log", "-1", "--format=%s"))
	assert.NotEqual(t, demoBase, gitCmd(t, demoWorktree, "rev-parse", "HEAD"))
	assert.Empty(t, gitCmd(t, demoWorktree, "status", "--porcelain"), "the demo change is fully committed")
	assert.Equal(t, apiBase, gitCmd(t, apiWorktree, "rev-parse", "HEAD"), "the other repository gets no commit")
	assert.Equal(t, "?? api.txt", gitCmd(t, apiWorktree, "status", "--porcelain"), "its change stays uncommitted")
	assert.Equal(t, enclosingHead, gitCmd(t, enclosing, "rev-parse", "HEAD"), "the enclosing repository gets no commit")
}
