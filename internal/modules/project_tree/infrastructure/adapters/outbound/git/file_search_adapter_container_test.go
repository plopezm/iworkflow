package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContainerFilesArePrefixedWithTheRepoFolderInNameOrder(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "untracked.txt", "new\n")
	require.NoError(t, os.Remove(filepath.Join(app, "base.txt")))
	api := filepath.Join(container, "api")
	newContainerRepo(t, api)
	writeContainerFile(t, api, "staged.txt", "staged\n")
	containerGit(t, api, "add", "staged.txt")
	writeContainerFile(t, container, "notes/todo.txt", "plain folder\n")
	writeContainerFile(t, container, ".cache/x.txt", "hidden\n")

	files, err := NewFileSearchAdapter().Files(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []string{"api/base.txt", "api/staged.txt", "app/untracked.txt"}, files)
}

func TestContainerInsideAnOuterRepositoryListsOnlyItsChildRepos(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	outer := t.TempDir()
	newContainerRepo(t, outer)
	writeContainerFile(t, outer, "outer-untracked.txt", "outer\n")
	container := filepath.Join(outer, "workspace")
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)

	files, err := NewFileSearchAdapter().Files(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []string{"app/base.txt"}, files)
}

func TestContainerWithoutChildReposListsNothingWithoutError(t *testing.T) {
	container := t.TempDir()
	writeContainerFile(t, container, "notes/todo.txt", "plain folder\n")

	files, err := NewFileSearchAdapter().Files(context.Background(), container)

	require.NoError(t, err)
	require.Empty(t, files)
}

func TestRepositoryRootListingIsUnchangedWithANestedRepo(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	root := t.TempDir()
	newContainerRepo(t, root)
	writeContainerFile(t, root, "folder/tracked.txt", "one\n")
	containerGit(t, root, "add", ".")
	containerGit(t, root, "commit", "-q", "-m", "add folder")
	newContainerRepo(t, filepath.Join(root, "folder", "inner"))

	files, err := NewFileSearchAdapter().Files(context.Background(), root)

	require.NoError(t, err)
	require.Equal(t, []string{"folder/inner/", "base.txt", "folder/tracked.txt"}, files)
}
