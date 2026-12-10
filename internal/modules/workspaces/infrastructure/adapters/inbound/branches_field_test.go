package inbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/workspaces/application"
	"iworkflow/internal/modules/workspaces/domain/models"
	"iworkflow/internal/modules/workspaces/domain/ports/outbound"
)

// fakeBranchGit is a repository at /repo with a local and a remote-tracking branch; it counts the fetches.
type fakeBranchGit struct {
	outbound.GitRepository
	fetches    int
	fetchError error
}

func (g *fakeBranchGit) Inspect(_ context.Context, path string) (models.GitRepositoryInfo, error) {
	if path != "/repo" {
		return models.GitRepositoryInfo{}, errors.New("not a repository")
	}
	return models.GitRepositoryInfo{Root: path, CurrentBranch: "main", HasCommits: true}, nil
}

func (g *fakeBranchGit) ListBranches(context.Context, string) ([]string, error) {
	return []string{"main", "origin/develop"}, nil
}

func (g *fakeBranchGit) RefreshRemotes(context.Context, string) error {
	g.fetches++
	return g.fetchError
}

func getBranches(t *testing.T, git *fakeBranchGit, query url.Values) string {
	t.Helper()
	handlers := NewHandlers(UseCases{ListBranchChoices: application.NewListBranchChoices(git)})
	router := chi.NewRouter()
	handlers.Mount(router)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workspaces/branches?"+query.Encode(), nil))
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

func TestBranchesFirstListingOffersRemoteBranchesWithoutFetchingAndAsksForTheRefresh(t *testing.T) {
	git := &fakeBranchGit{}

	body := getBranches(t, git, url.Values{"path": {"/repo"}, "base_branch": {"main"}})

	assert.Zero(t, git.fetches, "the first listing never fetches")
	assert.Contains(t, body, `<option value="origin/develop"`)
	assert.Contains(t, body, `<option value="main" selected`)
	assert.Contains(t, body, `hx-get="/workspaces/branches?refresh=1"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
}

func TestBranchesRefreshFetchesOnceAndKeepsThePickedBranch(t *testing.T) {
	git := &fakeBranchGit{}

	body := getBranches(t, git, url.Values{"path": {"/repo"}, "base_branch": {"origin/develop"}, "refresh": {"1"}})

	assert.Equal(t, 1, git.fetches)
	assert.Contains(t, body, `<option value="origin/develop" selected`)
	assert.NotContains(t, body, "refresh=1", "the refreshed answer does not ask again")
}

func TestBranchesStillListWhenTheFetchFails(t *testing.T) {
	git := &fakeBranchGit{fetchError: errors.New("unreachable")}

	body := getBranches(t, git, url.Values{"path": {"/repo"}, "refresh": {"1"}})

	assert.Contains(t, body, `<option value="origin/develop"`)
}

func TestBranchesOfAFolderThatIsNotARepositoryStayATextField(t *testing.T) {
	git := &fakeBranchGit{}

	body := getBranches(t, git, url.Values{"path": {"/plain"}, "base_branch": {"trunk"}})

	assert.Zero(t, git.fetches)
	assert.Contains(t, body, `name="base_branch"`)
	assert.Contains(t, body, `value="trunk"`)
	assert.NotContains(t, body, "<select")
}

func TestBranchesEditKeepsTheSavedBranchEvenWhenTheListLacksIt(t *testing.T) {
	git := &fakeBranchGit{}

	body := getBranches(t, git, url.Values{"path": {"/repo"}, "base_branch": {"gone"}, "slot": {"edit"}})

	assert.Contains(t, body, `<option value="gone" selected`)
	assert.NotContains(t, body, `<option value=""`, "an empty branch of the edit tab would keep the saved one: no such option")
}
