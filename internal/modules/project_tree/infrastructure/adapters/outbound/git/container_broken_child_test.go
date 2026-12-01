package git

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// captureWarnings routes the default slog logger into a buffer for the rest of the test.
func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

// newBrokenContainerRepo creates a child folder whose .git file points at a folder that does not
// exist: a worktree whose repository was moved or removed.
func newBrokenContainerRepo(t *testing.T, dir string) {
	t.Helper()
	writeContainerFile(t, dir, ".git", "gitdir: "+filepath.Join(t.TempDir(), "missing")+"\n")
}

func TestContainerChangesSkipABrokenChildAndKeepTheHealthyOnes(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "changed\n")
	newBrokenContainerRepo(t, filepath.Join(container, "api"))
	warnings := captureWarnings(t)

	changes, err := NewStatusAdapter().Changes(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []models.GitChange{
		{Path: "app/base.txt", Kind: models.GitChangeModified, Unstaged: true},
	}, changes)
	require.Contains(t, warnings.String(), "level=WARN")
	require.Contains(t, warnings.String(), "repo=api")
}

func TestContainerFilesSkipABrokenChildAndKeepTheHealthyOnes(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "untracked.txt", "new\n")
	newBrokenContainerRepo(t, filepath.Join(container, "api"))
	warnings := captureWarnings(t)

	files, err := NewFileSearchAdapter().Files(context.Background(), container)

	require.NoError(t, err)
	require.Equal(t, []string{"app/untracked.txt", "app/base.txt"}, files)
	require.Contains(t, warnings.String(), "level=WARN")
	require.Contains(t, warnings.String(), "repo=api")
}

func TestContainerChangesFailWhenEveryChildIsBroken(t *testing.T) {
	container := t.TempDir()
	newBrokenContainerRepo(t, filepath.Join(container, "api"))
	newBrokenContainerRepo(t, filepath.Join(container, "web"))
	warnings := captureWarnings(t)

	changes, err := NewStatusAdapter().Changes(context.Background(), container)

	require.Error(t, err)
	require.Nil(t, changes)
	require.Contains(t, err.Error(), "api")
	require.Contains(t, err.Error(), "web")
	require.Contains(t, warnings.String(), "repo=api")
	require.Contains(t, warnings.String(), "repo=web")
}

func TestContainerFilesFailWhenEveryChildIsBroken(t *testing.T) {
	container := t.TempDir()
	newBrokenContainerRepo(t, filepath.Join(container, "api"))
	newBrokenContainerRepo(t, filepath.Join(container, "web"))
	captureWarnings(t)

	files, err := NewFileSearchAdapter().Files(context.Background(), container)

	require.Error(t, err)
	require.Nil(t, files)
	require.Contains(t, err.Error(), "api")
	require.Contains(t, err.Error(), "web")
}

func TestRepositoryRootWithABrokenNestedGitFileIsReadAsBefore(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	root := t.TempDir()
	newContainerRepo(t, root)
	writeContainerFile(t, root, "changed.txt", "x\n")
	newBrokenContainerRepo(t, filepath.Join(root, "broken"))
	warnings := captureWarnings(t)

	changes, err := NewStatusAdapter().Changes(context.Background(), root)
	require.NoError(t, err)
	files, err := NewFileSearchAdapter().Files(context.Background(), root)
	require.NoError(t, err)

	require.Equal(t, []models.GitChange{
		{Path: "changed.txt", Kind: models.GitChangeUntracked, Unstaged: true},
	}, changes)
	require.Equal(t, []string{"changed.txt", "base.txt"}, files)
	require.NotContains(t, warnings.String(), "level=WARN")
}
