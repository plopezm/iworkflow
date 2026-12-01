package git

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

func TestContainerChangesArePrefixedWithTheRepoFolderInNameOrder(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, app, "untracked.txt", "new\n")
	api := filepath.Join(container, "api")
	newContainerRepo(t, api)
	writeContainerFile(t, api, "staged.txt", "staged\n")
	containerGit(t, api, "add", "staged.txt")

	changes, err := NewStatusAdapter().Changes(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{
		{Path: "api/staged.txt", Kind: models.GitChangeAdded, Staged: true},
		{Path: "app/base.txt", Kind: models.GitChangeModified, Unstaged: true},
		{Path: "app/untracked.txt", Kind: models.GitChangeUntracked, Unstaged: true},
	}, changes)
}

func TestContainerSkipsHiddenAndNonRepositoryFolders(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, container, "notes/todo.txt", "plain folder\n")
	hidden := filepath.Join(container, ".cache")
	newContainerRepo(t, hidden)
	writeContainerFile(t, hidden, "base.txt", "changed\n")

	changes, err := NewStatusAdapter().Changes(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{
		{Path: "app/base.txt", Kind: models.GitChangeModified, Unstaged: true},
	}, changes)
}

func TestContainerInsideAnOuterRepositoryReportsOnlyItsChildRepos(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	outer := t.TempDir()
	newContainerRepo(t, outer)
	writeContainerFile(t, outer, "base.txt", "outer change\n")
	writeContainerFile(t, outer, "outer-untracked.txt", "outer\n")
	container := filepath.Join(outer, "workspace")
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "inner change\n")

	changes, err := NewStatusAdapter().Changes(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{
		{Path: "app/base.txt", Kind: models.GitChangeModified, Unstaged: true},
	}, changes)
}

func TestContainerWithoutChildReposHasNoChanges(t *testing.T) {
	container := t.TempDir()
	writeContainerFile(t, container, "notes/todo.txt", "plain folder\n")

	changes, err := NewStatusAdapter().Changes(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{}, changes)
}

func TestRepositoryRootWithANestedRepoKeepsItsOwnChanges(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	root := t.TempDir()
	newContainerRepo(t, root)
	writeContainerFile(t, root, "folder/tracked.txt", "one\n")
	containerGit(t, root, "add", ".")
	containerGit(t, root, "commit", "-q", "-m", "add folder")
	writeContainerFile(t, root, "folder/tracked.txt", "two\n")
	newContainerRepo(t, filepath.Join(root, "folder", "inner"))

	changes, err := NewStatusAdapter().Changes(context.Background(), root)

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{
		{Path: "folder/tracked.txt", Kind: models.GitChangeModified, Unstaged: true},
		{Path: "folder/inner", Kind: models.GitChangeUntracked, Unstaged: true},
	}, changes)
}

func TestFolderInsideAnOuterRepositoryStillReportsTheOuterChangesRelativeToIt(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	outer := t.TempDir()
	newContainerRepo(t, outer)
	writeContainerFile(t, outer, "plain/tracked.txt", "one\n")
	containerGit(t, outer, "add", ".")
	containerGit(t, outer, "commit", "-q", "-m", "add plain")
	writeContainerFile(t, outer, "plain/tracked.txt", "two\n")

	changes, err := NewStatusAdapter().Changes(context.Background(), filepath.Join(outer, "plain"))

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{
		{Path: "tracked.txt", Kind: models.GitChangeModified, Unstaged: true},
	}, changes)
}
