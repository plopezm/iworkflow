package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

// useWriteTestIdentity gives the commits of a test an author and a committer.
func useWriteTestIdentity(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
}

// writeGitOutput runs git in dir and returns its trimmed standard output.
func writeGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	output, err := exec.CommandContext(context.Background(), "git", full...).Output()
	require.NoError(t, err, "git %v", args)
	return strings.TrimSpace(string(output))
}

// readContainerFile returns the content of rel under root.
func readContainerFile(t *testing.T, root string, rel string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Clean(filepath.Join(root, rel)))
	require.NoError(t, err)
	return string(content)
}

// stagedNames lists the staged paths of the repository at dir.
func stagedNames(t *testing.T, dir string) string {
	t.Helper()
	return writeGitOutput(t, dir, "diff", "--cached", "--name-only")
}

func TestContainerStageAndUnstageRouteEachPathToItsRepo(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, api, "base.txt", "changed\n")
	adapter := NewStatusAdapter()

	require.NoError(t, adapter.Stage(context.Background(), container, []string{"app/base.txt"}))
	require.Equal(t, "base.txt", stagedNames(t, app))
	require.Empty(t, stagedNames(t, api))

	require.NoError(t, adapter.Stage(context.Background(), container, []string{"api/base.txt"}))
	require.Equal(t, "base.txt", stagedNames(t, api))

	require.NoError(t, adapter.Unstage(context.Background(), container, []string{"app/base.txt"}))
	require.Empty(t, stagedNames(t, app))
	require.Equal(t, "base.txt", stagedNames(t, api))
}

func TestContainerStageAndUnstageWithoutPathsCoverEveryRepo(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, api, "base.txt", "changed\n")
	adapter := NewStatusAdapter()

	require.NoError(t, adapter.Stage(context.Background(), container, nil))
	require.Equal(t, "base.txt", stagedNames(t, app))
	require.Equal(t, "base.txt", stagedNames(t, api))

	require.NoError(t, adapter.Unstage(context.Background(), container, nil))
	require.Empty(t, stagedNames(t, app))
	require.Empty(t, stagedNames(t, api))
}

func TestContainerDiscardRestoresOrRemovesThePathsOfOneRepo(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, app, "new.txt", "new\n")
	writeContainerFile(t, app, "added.txt", "added\n")
	writeGitOutput(t, app, "add", "added.txt")
	writeContainerFile(t, api, "base.txt", "api changed\n")

	err := NewStatusAdapter().Discard(context.Background(), container, []string{"app/base.txt", "app/new.txt", "app/added.txt"})

	require.NoError(t, err)
	require.Equal(t, "one\n", readContainerFile(t, app, "base.txt"))
	require.NoFileExists(t, filepath.Join(app, "new.txt"))
	require.NoFileExists(t, filepath.Join(app, "added.txt"))
	require.Empty(t, stagedNames(t, app))
	require.Equal(t, "api changed\n", readContainerFile(t, api, "base.txt"))
}

func TestContainerPathsOutsideTheChildReposAreRejectedBeforeGitRuns(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, container, "loose.txt", "loose\n")
	adapter := NewStatusAdapter()
	ctx := context.Background()

	for _, path := range []string{"nope/base.txt", "loose.txt", "app"} {
		require.Equal(t, treeerrors.PathNotFound(path), adapter.Stage(ctx, container, []string{path}), path)
		require.Equal(t, treeerrors.PathNotFound(path), adapter.Unstage(ctx, container, []string{path}), path)
		require.Equal(t, treeerrors.PathNotFound(path), adapter.Discard(ctx, container, []string{path}), path)
	}
	require.Equal(t, treeerrors.PathNotFound("nope/base.txt"), adapter.Stage(ctx, container, []string{"app/base.txt", "nope/base.txt"}))
	require.Empty(t, stagedNames(t, app), "a rejected request must not stage the valid path either")
	require.Equal(t, "changed\n", readContainerFile(t, app, "base.txt"))
	require.Equal(t, treeerrors.PathNotFound("app/missing.txt"), adapter.Discard(ctx, container, []string{"app/missing.txt"}))
	require.Equal(t, "changed\n", readContainerFile(t, app, "base.txt"))
	require.Equal(t, treeerrors.InvalidPath(""), adapter.Discard(ctx, container, nil))
}

func TestContainerBaseContentReturnsTheHeadOfTheChildRepo(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "two\n")
	adapter := NewStatusAdapter()
	ctx := context.Background()

	base, err := adapter.BaseContent(ctx, container, "app/base.txt")

	require.NoError(t, err)
	require.NotNil(t, base)
	require.Equal(t, "one\n", *base)

	missing, err := adapter.BaseContent(ctx, container, "app/missing.txt")
	require.NoError(t, err)
	require.Nil(t, missing)

	unknown, err := adapter.BaseContent(ctx, container, "nope/base.txt")
	require.NoError(t, err)
	require.Nil(t, unknown)

	_, err = adapter.BaseContent(ctx, container, "../base.txt")
	require.Equal(t, treeerrors.InvalidPath("../base.txt"), err)
}

func TestContainerCommitCreatesOneCommitPerRepoWithTheSameMessage(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, api, "base.txt", "changed\n")
	adapter := NewStatusAdapter()
	require.NoError(t, adapter.Stage(context.Background(), container, nil))

	require.NoError(t, adapter.Commit(context.Background(), container, "one message"))

	for _, repo := range []string{app, api} {
		require.Equal(t, "2", writeGitOutput(t, repo, "rev-list", "--count", "HEAD"))
		require.Equal(t, "one message", writeGitOutput(t, repo, "log", "-1", "--format=%s"))
		require.Empty(t, stagedNames(t, repo))
	}
}

func TestContainerCommitOnlyTouchesTheRepoWithStagedChanges(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, api, "base.txt", "changed\n")
	adapter := NewStatusAdapter()
	require.NoError(t, adapter.Stage(context.Background(), container, []string{"api/base.txt"}))
	appHead := writeGitOutput(t, app, "rev-parse", "HEAD")

	require.NoError(t, adapter.Commit(context.Background(), container, "api only"))

	require.Equal(t, "2", writeGitOutput(t, api, "rev-list", "--count", "HEAD"))
	require.Equal(t, "api only", writeGitOutput(t, api, "log", "-1", "--format=%s"))
	require.Equal(t, appHead, writeGitOutput(t, app, "rev-parse", "HEAD"))
	require.Equal(t, "base.txt", writeGitOutput(t, app, "diff", "--name-only"))
}

func TestContainerCommitWithNothingStagedFailsLikeASingleRepo(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "changed\n")
	writeContainerFile(t, api, "base.txt", "changed\n")
	solo := filepath.Join(t.TempDir(), "solo")
	newContainerRepo(t, solo)
	writeContainerFile(t, solo, "base.txt", "changed\n")
	adapter := NewStatusAdapter()

	expected := adapter.Commit(context.Background(), solo, "message")
	actual := adapter.Commit(context.Background(), container, "message")

	require.Error(t, expected)
	require.Equal(t, expected, actual)
	require.Equal(t, "1", writeGitOutput(t, app, "rev-list", "--count", "HEAD"))
	require.Equal(t, "1", writeGitOutput(t, api, "rev-list", "--count", "HEAD"))
}

func TestContainerCommitStopsAtTheFailingRepoAndNamesTheCommittedOnes(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	api := filepath.Join(container, "api")
	web := filepath.Join(container, "web")
	zed := filepath.Join(container, "zed")
	for _, repo := range []string{api, web, zed} {
		newContainerRepo(t, repo)
		writeContainerFile(t, repo, "base.txt", "changed\n")
	}
	adapter := NewStatusAdapter()
	require.NoError(t, adapter.Stage(context.Background(), container, nil))
	// An index lock makes the commit of web fail after api has already committed.
	writeContainerFile(t, web, ".git/index.lock", "")

	err := adapter.Commit(context.Background(), container, "message")

	require.Error(t, err)
	require.ErrorIs(t, err, treeerrors.CommitFailed(""))
	require.ErrorContains(t, err, "web: ")
	require.ErrorContains(t, err, "(ya con commit: api)")
	require.Equal(t, "2", writeGitOutput(t, api, "rev-list", "--count", "HEAD"))
	require.Equal(t, "1", writeGitOutput(t, web, "rev-list", "--count", "HEAD"))
	require.Equal(t, "1", writeGitOutput(t, zed, "rev-list", "--count", "HEAD"))
	require.Equal(t, "base.txt", stagedNames(t, zed))
}

func TestContainerInsideAnOuterRepositoryNeverTouchesTheOuterRepo(t *testing.T) {
	useWriteTestIdentity(t)
	outer := t.TempDir()
	newContainerRepo(t, outer)
	writeContainerFile(t, outer, "outer.txt", "outer\n")
	writeGitOutput(t, outer, "add", "outer.txt")
	writeContainerFile(t, outer, "base.txt", "outer change\n")
	container := filepath.Join(outer, "workspace")
	app := filepath.Join(container, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "inner change\n")
	outerHead := writeGitOutput(t, outer, "rev-parse", "HEAD")
	adapter := NewStatusAdapter()
	ctx := context.Background()

	require.NoError(t, adapter.Stage(ctx, container, []string{"app/base.txt"}))
	require.NoError(t, adapter.Commit(ctx, container, "inner"))

	require.Equal(t, "2", writeGitOutput(t, app, "rev-list", "--count", "HEAD"))
	require.Equal(t, outerHead, writeGitOutput(t, outer, "rev-parse", "HEAD"))
	require.Equal(t, "outer.txt", stagedNames(t, outer))
	require.Equal(t, "base.txt", writeGitOutput(t, outer, "diff", "--name-only"))

	// Nothing staged inside the container: the outer repository must not be committed either.
	err := adapter.Commit(ctx, container, "again")
	require.Error(t, err)
	require.Equal(t, outerHead, writeGitOutput(t, outer, "rev-parse", "HEAD"))
	require.Equal(t, "outer.txt", stagedNames(t, outer))

	writeContainerFile(t, app, "base.txt", "unsaved\n")
	require.NoError(t, adapter.Discard(ctx, container, []string{"app/base.txt"}))
	require.Equal(t, "inner change\n", readContainerFile(t, app, "base.txt"))
	require.Equal(t, "outer change\n", readContainerFile(t, outer, "base.txt"))
}

func TestRepositoryRootKeepsItsOwnWriteBehaviourWithANestedRepo(t *testing.T) {
	useWriteTestIdentity(t)
	root := t.TempDir()
	newContainerRepo(t, root)
	app := filepath.Join(root, "app")
	newContainerRepo(t, app)
	writeContainerFile(t, app, "base.txt", "inner change\n")
	writeContainerFile(t, root, "base.txt", "changed\n")
	writeContainerFile(t, root, "new.txt", "new\n")
	adapter := NewStatusAdapter()
	ctx := context.Background()

	require.NoError(t, adapter.Stage(ctx, root, []string{"base.txt"}))
	require.Equal(t, "base.txt", stagedNames(t, root))
	require.Empty(t, stagedNames(t, app))

	base, err := adapter.BaseContent(ctx, root, "base.txt")
	require.NoError(t, err)
	require.Equal(t, "one\n", *base)
	nested, err := adapter.BaseContent(ctx, root, "app/base.txt")
	require.NoError(t, err)
	require.Nil(t, nested, "the root repository must not route app/base.txt to the nested repository")

	require.Equal(t, treeerrors.PathNotFound("app/base.txt"), adapter.Discard(ctx, root, []string{"app/base.txt"}))
	require.NoError(t, adapter.Discard(ctx, root, []string{"new.txt"}))
	require.NoFileExists(t, filepath.Join(root, "new.txt"))
	require.NoError(t, adapter.Unstage(ctx, root, []string{"base.txt"}))
	require.Empty(t, stagedNames(t, root))
	require.NoError(t, adapter.Discard(ctx, root, []string{"base.txt"}))
	require.Equal(t, "one\n", readContainerFile(t, root, "base.txt"))

	writeContainerFile(t, root, "base.txt", "again\n")
	require.NoError(t, adapter.Stage(ctx, root, []string{"base.txt"}))
	require.NoError(t, adapter.Commit(ctx, root, "root only"))
	require.Equal(t, "2", writeGitOutput(t, root, "rev-list", "--count", "HEAD"))
	require.Equal(t, "root only", writeGitOutput(t, root, "log", "-1", "--format=%s"))

	nothing := adapter.Commit(ctx, root, "nothing")
	require.True(t, errors.Is(nothing, treeerrors.CommitFailed("")))
}
