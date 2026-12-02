package git

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

func TestContainerDiscardRestoresTrackedFilesInTwoRepos(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "app changed\n")
	writeContainerFile(t, api, "base.txt", "api changed\n")
	writeContainerFile(t, api, "new.txt", "new\n")

	err := NewStatusAdapter().Discard(context.Background(), container, []string{"app/base.txt", "api/base.txt", "api/new.txt"})

	require.NoError(t, err)
	require.Equal(t, "one\n", readContainerFile(t, app, "base.txt"))
	require.Equal(t, "one\n", readContainerFile(t, api, "base.txt"))
	require.NoFileExists(t, filepath.Join(api, "new.txt"))
	require.Empty(t, writeGitOutput(t, app, "status", "--porcelain"))
	require.Empty(t, writeGitOutput(t, api, "status", "--porcelain"))
}

func TestContainerDiscardContinuesAfterOneRepoFailsAndJoinsItsError(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "app changed\n")
	writeContainerFile(t, api, "base.txt", "api changed\n")
	// A lock file makes every index write in api fail, whatever the permissions. api is visited
	// before app (directory-name order), so the failure comes first and the loop must go on.
	writeContainerFile(t, api, ".git/index.lock", "")

	err := NewStatusAdapter().Discard(context.Background(), container, []string{"api/base.txt", "app/base.txt"})

	require.Error(t, err)
	require.ErrorContains(t, err, "index.lock", "the error must say what blocked the failing repo")
	require.ErrorContains(t, err, filepath.Join(container, "api"), "the error must name the failing repo")
	require.NotContains(t, err.Error(), filepath.Join(container, "app"), "the healthy repo must not be blamed")
	require.Equal(t, "one\n", readContainerFile(t, app, "base.txt"), "the healthy repo IS discarded")
	require.Equal(t, "api changed\n", readContainerFile(t, api, "base.txt"), "the failing repo keeps its change")
}

func TestContainerDiscardWithAnUnknownPathChangesNothingInAnyRepo(t *testing.T) {
	useWriteTestIdentity(t)
	container := t.TempDir()
	app := filepath.Join(container, "app")
	api := filepath.Join(container, "api")
	newContainerRepo(t, app)
	newContainerRepo(t, api)
	writeContainerFile(t, app, "base.txt", "app changed\n")
	writeContainerFile(t, api, "base.txt", "api changed\n")
	adapter := NewStatusAdapter()
	ctx := context.Background()

	require.Equal(t, treeerrors.PathNotFound("app/missing.txt"),
		adapter.Discard(ctx, container, []string{"app/base.txt", "app/missing.txt"}))
	require.Equal(t, treeerrors.PathNotFound("app/missing.txt"),
		adapter.Discard(ctx, container, []string{"api/base.txt", "app/missing.txt"}))

	require.Equal(t, "app changed\n", readContainerFile(t, app, "base.txt"))
	require.Equal(t, "api changed\n", readContainerFile(t, api, "base.txt"))
}
