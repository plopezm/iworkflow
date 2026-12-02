package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// containerGit runs git in dir with a test identity and fails the test on error.
func containerGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	output, err := exec.CommandContext(context.Background(), "git", full...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, output)
}

// writeContainerFile writes rel under root, creating its parent folders.
func writeContainerFile(t *testing.T, root string, rel string, content string) {
	t.Helper()
	target := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
	require.NoError(t, os.WriteFile(target, []byte(content), 0o600))
}

// newContainerRepo creates a repository at dir with one committed file, base.txt.
func newContainerRepo(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o750))
	containerGit(t, dir, "init", "-q")
	writeContainerFile(t, dir, "base.txt", "one\n")
	containerGit(t, dir, "add", ".")
	containerGit(t, dir, "commit", "-q", "-m", "init")
}

func TestContainerRepositoriesAreTheChildrenWithAGitEntryInNameOrder(t *testing.T) {
	root := t.TempDir()
	newContainerRepo(t, filepath.Join(root, "zeta"))
	// A worktree-style child has a .git file, not a folder.
	writeContainerFile(t, root, "alpha/.git", "gitdir: /elsewhere\n")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "plain", "sub"), 0o750))
	newContainerRepo(t, filepath.Join(root, ".hidden"))
	writeContainerFile(t, root, "plain-file.txt", "x\n")

	names, ok := containerRepos(root)

	require.True(t, ok)
	require.Equal(t, []string{"alpha", "zeta"}, names)
}

func TestARootWithItsOwnGitEntryIsNotAContainer(t *testing.T) {
	root := t.TempDir()
	newContainerRepo(t, root)
	newContainerRepo(t, filepath.Join(root, "nested"))

	_, ok := containerRepos(root)

	require.False(t, ok)
}

func TestAFolderWithoutChildRepositoriesIsNotAContainer(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "plain"), 0o750))
	writeContainerFile(t, root, "notes.txt", "x\n")

	_, ok := containerRepos(root)

	require.False(t, ok)
}

func TestAMissingRootIsNotAContainer(t *testing.T) {
	_, ok := containerRepos(filepath.Join(t.TempDir(), "missing"))

	require.False(t, ok)
}
