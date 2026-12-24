package code_hosting_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/infrastructure/adapters/outbound/api"
)

// collabPage builds a page for the tests, failing the test when the page is not valid.
func collabPage(t *testing.T, number int, size int) models.Page {
	t.Helper()
	page, err := models.NewPage(number, size)
	require.NoError(t, err)
	return page
}

func collabDraft(t *testing.T, title string, description string) models.NewIssue {
	t.Helper()
	draft, err := models.NewIssueDraft(title, description)
	require.NoError(t, err)
	return draft
}

func TestGitHubListRepositoriesPagesAndMapsTheRepos(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v3/user/repos?per_page=10&page=2",
		status: 200,
		body:   `[{"full_name":"acme/app","description":"d","default_branch":"main","html_url":"http://gh/acme/app","private":true}]`,
	})

	repos, err := api.NewGitHubClient(api.NewClientManager()).ListRepositories(context.Background(), gitHubSettings(t, provider), collabPage(t, 2, 10))

	require.NoError(t, err)
	require.Equal(t, []models.Repository{{Project: "acme/app", Description: "d", DefaultBranch: "main", WebURL: "http://gh/acme/app", Private: true}}, repos)
	assertGitHubHeaders(t, provider.requests()[0])
}

func TestGitHubListIssuesSkipsPullRequestsAndMapsTheAuthor(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v3/repos/acme/app/issues?state=open&per_page=20&page=1",
		status: 200,
		body: `[{"number":3,"title":"Bug","body":"x","state":"open","html_url":"http://gh/i/3","user":{"login":"pablo"}},` +
			`{"number":4,"title":"PR","body":"","state":"open","html_url":"http://gh/pr/4","user":{"login":"pablo"},"pull_request":{"url":"u"}}]`,
	})

	issues, err := api.NewGitHubClient(api.NewClientManager()).ListIssues(context.Background(), gitHubSettings(t, provider), "acme/app", models.StateOpen, collabPage(t, 1, 20))

	require.NoError(t, err)
	require.Equal(t, []models.Issue{{Number: 3, Title: "Bug", Description: "x", State: "open", Author: "pablo", WebURL: "http://gh/i/3"}}, issues)
}

func TestGitHubGetIssueReadsOneIssue(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v3/repos/acme/app/issues/3",
		status: 200,
		body:   `{"number":3,"title":"Bug","body":"x","state":"closed","html_url":"http://gh/i/3","user":{"login":"pablo"}}`,
	})

	issue, err := api.NewGitHubClient(api.NewClientManager()).GetIssue(context.Background(), gitHubSettings(t, provider), "acme/app", 3)

	require.NoError(t, err)
	require.Equal(t, models.Issue{Number: 3, Title: "Bug", Description: "x", State: "closed", Author: "pablo", WebURL: "http://gh/i/3"}, issue)
}

func TestGitHubCreateIssuePostsTitleAndBody(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "POST /api/v3/repos/acme/app/issues",
		status: 201,
		body:   `{"number":8,"title":"Nuevo","body":"cuerpo","state":"open","html_url":"http://gh/i/8","user":{"login":"pablo"}}`,
	})

	issue, err := api.NewGitHubClient(api.NewClientManager()).CreateIssue(context.Background(), gitHubSettings(t, provider), "acme/app", collabDraft(t, "Nuevo", "cuerpo"))

	require.NoError(t, err)
	require.Equal(t, uint64(8), issue.Number)
	seen := provider.requests()[0]
	require.JSONEq(t, `{"title":"Nuevo","body":"cuerpo"}`, seen.body)
}

func TestGitHubListPullRequestsPassesTheStateAndMapsTheBody(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v3/repos/acme/app/pulls?state=all&per_page=20&page=1",
		status: 200,
		body:   `[{"number":7,"title":"T","body":"cuerpo","state":"open","html_url":"http://gh/acme/app/pull/7","head":{"ref":"iwf/x","sha":"abc"},"base":{"ref":"main","sha":"d"}}]`,
	})

	changes, err := api.NewGitHubClient(api.NewClientManager()).ListMergeRequests(context.Background(), gitHubSettings(t, provider), "acme/app", models.StateAll, collabPage(t, 1, 20))

	require.NoError(t, err)
	require.Len(t, changes, 1)
	require.Equal(t, uint64(7), changes[0].IID)
	require.Equal(t, "cuerpo", changes[0].Description)
	require.Equal(t, "iwf/x", changes[0].SourceBranch)
	require.Equal(t, "opened", changes[0].State)
}

func TestGitHubListMapsMergedAtToMergedAndNoMergedAtToClosed(t *testing.T) {
	// The list endpoint carries merged_at and not merged: a closed pull request with a merged_at was merged.
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v3/repos/acme/app/pulls?state=closed&per_page=20&page=1",
		status: 200,
		body:   `[{"number":9,"title":"M","state":"closed","html_url":"u9","merged_at":"2026-01-01T00:00:00Z","head":{"ref":"iwf/a","sha":"a"},"base":{"ref":"main","sha":"d"}},{"number":8,"title":"C","state":"closed","html_url":"u8","merged_at":null,"head":{"ref":"iwf/b","sha":"b"},"base":{"ref":"main","sha":"d"}}]`,
	})

	changes, err := api.NewGitHubClient(api.NewClientManager()).ListMergeRequests(context.Background(), gitHubSettings(t, provider), "acme/app", models.StateClosed, collabPage(t, 1, 20))

	require.NoError(t, err)
	require.Len(t, changes, 2)
	require.Equal(t, "merged", changes[0].State)
	require.Equal(t, "closed", changes[1].State)
}

func TestGitHubCreateCommentPostsTheBodyToTheThread(t *testing.T) {
	provider := newFakeProvider(t,
		scriptedRoute{target: "GET /api/v3/repos/acme/app/issues/3", status: 200, body: `{"number":3,"pull_request":{"url":"x"}}`},
		scriptedRoute{target: "POST /api/v3/repos/acme/app/issues/3/comments", status: 201, body: `{"id":99,"body":"hola"}`},
	)

	comment, err := api.NewGitHubClient(api.NewClientManager()).CreateComment(context.Background(), gitHubSettings(t, provider), "acme/app", models.ThreadChange, 3, "hola")

	require.NoError(t, err)
	require.Equal(t, uint64(99), comment.ID)
	seen := provider.requests()
	require.Len(t, seen, 2, "the number is checked before the comment is posted")
	require.JSONEq(t, `{"body":"hola"}`, seen[1].body)
}

func TestGitHubCreateCommentRefusesAThreadThatDoesNotMatchTheNumber(t *testing.T) {
	provider := newFakeProvider(t,
		scriptedRoute{target: "GET /api/v3/repos/acme/app/issues/3", status: 200, body: `{"number":3,"pull_request":{"url":"x"}}`},
		scriptedRoute{target: "GET /api/v3/repos/acme/app/issues/4", status: 200, body: `{"number":4}`},
		scriptedRoute{target: "POST /api/v3/repos/acme/app/issues/3/comments", status: 201, body: `{"id":1}`},
		scriptedRoute{target: "POST /api/v3/repos/acme/app/issues/4/comments", status: 201, body: `{"id":2}`},
	)
	client := api.NewGitHubClient(api.NewClientManager())
	settings := gitHubSettings(t, provider)

	_, err := client.CreateComment(context.Background(), settings, "acme/app", models.ThreadIssue, 3, "hola")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
	_, err = client.CreateComment(context.Background(), settings, "acme/app", models.ThreadChange, 4, "hola")
	require.ErrorIs(t, err, codeerrors.InvalidInput(""))
	for _, seen := range provider.requests() {
		require.NotEqual(t, "POST", seen.method, "a refused comment is never posted")
	}

	issueComment, err := client.CreateComment(context.Background(), settings, "acme/app", models.ThreadIssue, 4, "hola")
	require.NoError(t, err)
	require.Equal(t, uint64(2), issueComment.ID)
	changeComment, err := client.CreateComment(context.Background(), settings, "acme/app", models.ThreadChange, 3, "hola")
	require.NoError(t, err)
	require.Equal(t, uint64(1), changeComment.ID)
}

func TestGitHubCollaborationErrorsNeverCarryTheToken(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v3/repos/acme/app/issues/404",
		status: 404,
		body:   `{"message":"Not Found"}`,
	})

	_, err := api.NewGitHubClient(api.NewClientManager()).GetIssue(context.Background(), gitHubSettings(t, provider), "acme/app", 404)

	require.True(t, codeerrors.IsAPIStatus(err, 404))
	require.NotContains(t, err.Error(), gitHubToken)
}

func TestGitHubCollaborationRedirectIsNeverFollowed(t *testing.T) {
	location := newFakeProvider(t)
	redirect := newRedirectingServer(t, location.URL()+"/api/v3/repos/acme/app/issues")

	_, err := api.NewGitHubClient(api.NewClientManager()).ListIssues(context.Background(), settingsFor(t, models.GitHub, redirect, gitHubToken), "acme/app", models.StateOpen, collabPage(t, 1, 20))

	require.ErrorIs(t, err, codeerrors.Redirected(models.GitHub, 302))
	require.Empty(t, location.requests(), "the token must never be sent to another host")
}

func TestGitLabListRepositoriesUsesMembershipAndMapsVisibility(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v4/projects?membership=true&simple=true&per_page=10&page=2",
		status: 200,
		body:   `[{"path_with_namespace":"acme/app","description":null,"default_branch":"main","web_url":"http://gl/acme/app","visibility":"private"}]`,
	})

	repos, err := api.NewGitLabClient(api.NewClientManager()).ListRepositories(context.Background(), gitLabSettings(t, provider), collabPage(t, 2, 10))

	require.NoError(t, err)
	require.Equal(t, []models.Repository{{Project: "acme/app", DefaultBranch: "main", WebURL: "http://gl/acme/app", Private: true}}, repos)
	require.Equal(t, gitLabToken, provider.requests()[0].privateToken)
}

func TestGitLabGetRepositoryEncodesTheNamespace(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v4/projects/acme%2Fapp",
		status: 200,
		body:   `{"path_with_namespace":"acme/app","description":"d","default_branch":"main","web_url":"http://gl/acme/app","visibility":"public"}`,
	})

	repo, err := api.NewGitLabClient(api.NewClientManager()).GetRepository(context.Background(), gitLabSettings(t, provider), "acme/app")

	require.NoError(t, err)
	require.Equal(t, models.Repository{Project: "acme/app", Description: "d", DefaultBranch: "main", WebURL: "http://gl/acme/app"}, repo)
}

func TestGitLabListIssuesMapsOpenedToOpenAndTheAuthor(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v4/projects/acme%2Fapp/issues?state=opened&per_page=20&page=1",
		status: 200,
		body:   `[{"iid":3,"title":"Bug","description":"d","state":"opened","web_url":"http://gl/i/3","author":{"username":"pablo"}}]`,
	})

	issues, err := api.NewGitLabClient(api.NewClientManager()).ListIssues(context.Background(), gitLabSettings(t, provider), "acme/app", models.StateOpen, collabPage(t, 1, 20))

	require.NoError(t, err)
	require.Equal(t, []models.Issue{{Number: 3, Title: "Bug", Description: "d", State: "open", Author: "pablo", WebURL: "http://gl/i/3"}}, issues)
}

func TestGitLabCreateIssuePostsTitleAndDescription(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "POST /api/v4/projects/acme%2Fapp/issues",
		status: 201,
		body:   `{"iid":8,"title":"Nuevo","description":"cuerpo","state":"opened","web_url":"http://gl/i/8","author":{"username":"pablo"}}`,
	})

	issue, err := api.NewGitLabClient(api.NewClientManager()).CreateIssue(context.Background(), gitLabSettings(t, provider), "acme/app", collabDraft(t, "Nuevo", "cuerpo"))

	require.NoError(t, err)
	require.Equal(t, uint64(8), issue.Number)
	require.JSONEq(t, `{"title":"Nuevo","description":"cuerpo"}`, provider.requests()[0].body)
}

func TestGitLabListMergeRequestsPassesTheStateAndMapsTheDescription(t *testing.T) {
	provider := newFakeProvider(t, scriptedRoute{
		target: "GET /api/v4/projects/acme%2Fapp/merge_requests?state=all&per_page=20&page=1",
		status: 200,
		body:   `[{"iid":5,"title":"T","description":"cuerpo","state":"merged","source_branch":"iwf/x","target_branch":"main","web_url":"http://gl/mr/5","sha":"s"}]`,
	})

	changes, err := api.NewGitLabClient(api.NewClientManager()).ListMergeRequests(context.Background(), gitLabSettings(t, provider), "acme/app", models.StateAll, collabPage(t, 1, 20))

	require.NoError(t, err)
	require.Len(t, changes, 1)
	require.Equal(t, uint64(5), changes[0].IID)
	require.Equal(t, "cuerpo", changes[0].Description)
	require.Equal(t, "merged", changes[0].State)
}

func TestGitLabCreateCommentUsesTheIssueOrTheMergeRequestThread(t *testing.T) {
	provider := newFakeProvider(t,
		scriptedRoute{target: "POST /api/v4/projects/acme%2Fapp/issues/3/notes", status: 201, body: `{"id":41,"body":"a"}`},
		scriptedRoute{target: "POST /api/v4/projects/acme%2Fapp/merge_requests/3/notes", status: 201, body: `{"id":42,"body":"b"}`},
	)
	client := api.NewGitLabClient(api.NewClientManager())

	issueComment, err := client.CreateComment(context.Background(), gitLabSettings(t, provider), "acme/app", models.ThreadIssue, 3, "a")
	require.NoError(t, err)
	changeComment, err := client.CreateComment(context.Background(), gitLabSettings(t, provider), "acme/app", models.ThreadChange, 3, "b")
	require.NoError(t, err)

	require.Equal(t, uint64(41), issueComment.ID)
	require.Equal(t, uint64(42), changeComment.ID)
	require.JSONEq(t, `{"body":"a"}`, provider.requests()[0].body)
}

func TestGitLabCollaborationRedirectIsNeverFollowed(t *testing.T) {
	location := newFakeProvider(t)
	redirect := newRedirectingServer(t, location.URL()+"/api/v4/projects/acme%2Fapp/issues")

	_, err := api.NewGitLabClient(api.NewClientManager()).ListIssues(context.Background(), settingsFor(t, models.GitLab, redirect, gitLabToken), "acme/app", models.StateAll, collabPage(t, 1, 20))

	require.ErrorIs(t, err, codeerrors.Redirected(models.GitLab, 302))
	require.Empty(t, location.requests(), "the token must never be sent to another host")
}
