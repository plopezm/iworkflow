package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGitHubIntegrationIdentityIsGitHub(t *testing.T) {
	gitHub, _ := chIntegrations(t, newChServer(t, 200, `[]`))
	require.Equal(t, "github", gitHub.ID())
	require.Equal(t, "GitHub", gitHub.Name())
}

func TestGitHubListIssuesCallsTheConfiguredHostWithTheTokenAndMapsThePage(t *testing.T) {
	server := newChServer(t, 200, `[{"number":3,"title":"Bug","body":"x","state":"open","html_url":"http://gh/i/3","user":{"login":"pablo"}}]`)
	gitHub, _ := chIntegrations(t, server)

	result, err := gitHub.Execute(context.Background(), "list_issues", json.RawMessage(`{"project":"acme/app"}`))

	require.NoError(t, err)
	require.JSONEq(t, `{"items":[{"number":3,"title":"Bug","description":"x","state":"open","author":"pablo","web_url":"http://gh/i/3"}],"page":1,"per_page":20}`, result)
	seen := server.seen()
	require.Len(t, seen, 1)
	require.Equal(t, "GET", seen[0].method)
	require.Equal(t, "/api/v3/repos/acme/app/issues?state=open&per_page=20&page=1", seen[0].uri)
	require.Equal(t, "Bearer "+chToken, seen[0].authorization)
}

func TestGitHubCreatePullRequestPostsTheBranchesAndReturnsTheRequest(t *testing.T) {
	server := newChServer(t, 201, `{"number":12,"title":"T","body":"d","state":"open","html_url":"http://gh/pr/12","head":{"ref":"iwf/x","sha":"s"},"base":{"ref":"main","sha":"b"}}`)
	gitHub, _ := chIntegrations(t, server)

	result, err := gitHub.Execute(context.Background(), "create_pull_request",
		json.RawMessage(`{"project":"acme/app","source_branch":"iwf/x","target_branch":"main","title":"T","description":"d"}`))

	require.NoError(t, err)
	require.JSONEq(t, `{"number":12,"title":"T","description":"d","state":"opened","source_branch":"iwf/x","target_branch":"main","web_url":"http://gh/pr/12"}`, result)
	seen := server.seen()
	require.Equal(t, "POST", seen[0].method)
	require.Equal(t, "/api/v3/repos/acme/app/pulls", seen[0].uri)
	require.JSONEq(t, `{"title":"T","head":"iwf/x","base":"main","body":"d"}`, seen[0].body)
}

func TestGitHubCommentOnAPullRequestUsesTheIssueThread(t *testing.T) {
	// The fake answers every request alike: the pull_request key makes the number a pull request for the thread check.
	server := newChServer(t, 201, `{"id":99,"body":"hola","pull_request":{}}`)
	gitHub, _ := chIntegrations(t, server)

	result, err := gitHub.Execute(context.Background(), "comment",
		json.RawMessage(`{"project":"acme/app","kind":"pull_request","number":3,"body":"hola"}`))

	require.NoError(t, err)
	require.JSONEq(t, `{"id":99,"kind":"pull_request","number":3}`, result)
	seen := server.seen()
	require.Len(t, seen, 2, "the number is checked before the comment is posted")
	require.Equal(t, "GET", seen[0].method)
	require.Equal(t, "/api/v3/repos/acme/app/issues/3/comments", seen[1].uri)
	require.JSONEq(t, `{"body":"hola"}`, seen[1].body)
}

func TestGitHubDoesNotRefuseTextThatLooksLikeAGitLabQuickAction(t *testing.T) {
	server := newChServer(t, 201, `{"id":5}`)
	gitHub, _ := chIntegrations(t, server)

	_, err := gitHub.Execute(context.Background(), "comment",
		json.RawMessage(`{"project":"acme/app","kind":"issue","number":3,"body":"/merge"}`))

	require.NoError(t, err)
	seen := server.seen()
	require.Len(t, seen, 2)
	require.Equal(t, "/api/v3/repos/acme/app/issues/3/comments", seen[1].uri)
}

func TestGitHubCreateIssueWritesOnlyWhenExecuted(t *testing.T) {
	server := newChServer(t, 201, `{"number":8,"title":"Nuevo","body":"d","state":"open","html_url":"http://gh/i/8","user":{"login":"pablo"}}`)
	gitHub, _ := chIntegrations(t, server)

	resource, err := gitHub.Resource("create_issue", json.RawMessage(`{"project":"acme/app","title":"Nuevo"}`))
	require.NoError(t, err)
	require.Equal(t, "acme/app", resource)
	require.Empty(t, server.seen(), "building the resource and the summary never calls the provider")

	_, err = gitHub.Execute(context.Background(), "create_issue", json.RawMessage(`{"project":"acme/app","title":"Nuevo","description":"d"}`))
	require.NoError(t, err)
	require.Equal(t, "/api/v3/repos/acme/app/issues", server.seen()[0].uri)
}

// GitHub serves pull requests on the issue endpoint too, where a merged one would read as a closed issue.
func TestGitHubGetIssueRefusesAPullRequest(t *testing.T) {
	server := newChServer(t, 200, `{"number":5,"title":"T","state":"closed","pull_request":{"merged_at":"2026-01-01T00:00:00Z"}}`)
	gitHub, _ := chIntegrations(t, server)

	result, err := gitHub.Execute(context.Background(), "get_issue", json.RawMessage(`{"project":"acme/app","number":5}`))

	require.ErrorContains(t, err, "get_pull_request")
	require.Empty(t, result)
}
