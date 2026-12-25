package tasks_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A low diff.renameLimit must not turn an edited rename into an added file, which would show its whole contents under the new name.
func TestDiffsFindRenamesUnderALowRenameLimit(t *testing.T) {
	repo := newGitRepository(t)
	for _, name := range []string{"one.txt", "two.txt"} {
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(name+" a\n"+name+" b\n"+name+" c\n"+name+" d\n"), 0o644))
	}
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "pi: files")
	adapter, _ := newAdapter(t)
	worktree := adapter.WorktreePath("demo", "1234-feature")
	require.NoError(t, adapter.Create(bg(), repo, "main", taskBranch, worktree))
	for _, name := range []string{"one.txt", "two.txt"} {
		gitCmd(t, worktree, "mv", name, "moved-"+name)
		require.NoError(t, os.WriteFile(filepath.Join(worktree, "moved-"+name), []byte(name+" a\n"+name+" b\n"+name+" c\n"+name+" d\nmore\n"), 0o644))
	}
	gitCmd(t, worktree, "add", "-A")
	gitCmd(t, worktree, "commit", "-q", "-m", "pi: move")
	gitCmd(t, repo, "config", "diff.renameLimit", "1")

	diff, err := adapter.DiffLive(bg(), worktree, "main")

	require.NoError(t, err)
	assert.Contains(t, diff.Patch, "rename from one.txt")
	assert.Contains(t, diff.Patch, "rename from two.txt")
}

// diff.submodule=diff must not inline the submodule's files, whose diff follows the submodule's own configuration.
func TestDiffsNeverInlineSubmoduleContents(t *testing.T) {
	upstream := newGitRepository(t)
	require.NoError(t, os.WriteFile(filepath.Join(upstream, "inner.txt"), []byte("INNER_BODY\n"), 0o644))
	gitCmd(t, upstream, "add", ".")
	gitCmd(t, upstream, "commit", "-q", "-m", "pi: inner")
	repo := newGitRepository(t)
	gitCmd(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", upstream, "sub")
	gitCmd(t, repo, "commit", "-q", "-m", "pi: submodule")
	adapter, _ := newAdapter(t)
	worktree := adapter.WorktreePath("demo", "1234-feature")
	require.NoError(t, adapter.Create(bg(), repo, "main", taskBranch, worktree))
	gitCmd(t, worktree, "-c", "protocol.file.allow=always", "submodule", "update", "-q", "--init")
	gitCmd(t, filepath.Join(worktree, "sub"), "mv", "inner.txt", "moved.txt")
	gitCmd(t, filepath.Join(worktree, "sub"), "config", "diff.renames", "false")
	gitCmd(t, repo, "config", "diff.submodule", "diff")

	diff, err := adapter.DiffLive(bg(), worktree, "main")

	require.NoError(t, err)
	assert.NotContains(t, diff.Patch, "INNER_BODY")
}
