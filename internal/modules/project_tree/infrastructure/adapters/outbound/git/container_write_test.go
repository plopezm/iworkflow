package git

import (
	"testing"

	"github.com/stretchr/testify/require"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

func TestContainerPathNamesAPathOnlyInsideAChildRepo(t *testing.T) {
	children := []string{"api", "app"}

	child, rest, ok := containerPath(children, "app/src/main.go")
	require.True(t, ok)
	require.Equal(t, "app", child)
	require.Equal(t, "src/main.go", rest)

	for _, path := range []string{"app", "app/", "web/main.go", "main.go", "", "application/x.go"} {
		_, _, ok := containerPath(children, path)
		require.False(t, ok, path)
	}
}

func TestRouteContainerPathsGroupsRestsByChildAndRejectsWholeRequests(t *testing.T) {
	children := []string{"api", "app"}

	routed, err := routeContainerPaths(children, []string{"app/a.go", "api/b.go", "app/c.go"})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"app": {"a.go", "c.go"}, "api": {"b.go"}}, routed)

	_, err = routeContainerPaths(children, []string{"app/a.go", "web/b.go"})
	require.Equal(t, treeerrors.PathNotFound("web/b.go"), err)

	_, err = routeContainerPaths(children, []string{"app/a.go", ""})
	require.Equal(t, treeerrors.InvalidPath(""), err)

	_, err = routeContainerPaths(children, []string{"../app/a.go"})
	require.Equal(t, treeerrors.InvalidPath("../app/a.go"), err)
}

func TestContainerCommitFailureNamesTheRepoAndTheCommittedOnes(t *testing.T) {
	require.Equal(t,
		treeerrors.CommitFailed("web: blocked (ya con commit: ninguno)"),
		containerCommitFailure("web", "blocked", nil))
	require.Equal(t,
		treeerrors.CommitFailed("zed: blocked (ya con commit: api, app)"),
		containerCommitFailure("zed", "blocked", []string{"api", "app"}))
}
