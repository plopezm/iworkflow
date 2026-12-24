package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGitLabIntegrationIdentityIsGitLab(t *testing.T) {
	_, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	require.Equal(t, "gitlab", gitLab.ID())
	require.Equal(t, "GitLab", gitLab.Name())
}

func TestGitLabListMergeRequestsEncodesTheProjectAndSendsThePrivateToken(t *testing.T) {
	server := newChServer(t, 200, `[{"iid":5,"title":"T","description":"d","state":"merged","source_branch":"iwf/x","target_branch":"main","web_url":"http://gl/mr/5","sha":"s"}]`)
	_, gitLab := chIntegrations(t, server)

	result, err := gitLab.Execute(context.Background(), "list_merge_requests", json.RawMessage(`{"project":"grp/sub/app","state":"all"}`))

	require.NoError(t, err)
	require.JSONEq(t, `{"items":[{"number":5,"title":"T","description":"d","state":"merged","source_branch":"iwf/x","target_branch":"main","web_url":"http://gl/mr/5"}],"page":1,"per_page":20}`, result)
	seen := server.seen()
	require.Equal(t, "/api/v4/projects/grp%2Fsub%2Fapp/merge_requests?state=all&per_page=20&page=1", seen[0].uri)
	require.Equal(t, chToken, seen[0].privateToken)
}

func TestGitLabCreateMergeRequestPostsTheBranchesAndTitle(t *testing.T) {
	server := newChServer(t, 201, `{"iid":12,"title":"T","description":"d","state":"opened","source_branch":"iwf/x","target_branch":"main","web_url":"http://gl/mr/12","sha":"s"}`)
	_, gitLab := chIntegrations(t, server)

	result, err := gitLab.Execute(context.Background(), "create_merge_request",
		json.RawMessage(`{"project":"acme/app","source_branch":"iwf/x","target_branch":"main","title":"T"}`))

	require.NoError(t, err)
	require.JSONEq(t, `{"number":12,"title":"T","description":"d","state":"opened","source_branch":"iwf/x","target_branch":"main","web_url":"http://gl/mr/12"}`, result)
	seen := server.seen()
	require.Equal(t, "POST", seen[0].method)
	require.Equal(t, "/api/v4/projects/acme%2Fapp/merge_requests", seen[0].uri)
	require.JSONEq(t, `{"source_branch":"iwf/x","target_branch":"main","title":"T","description":""}`, seen[0].body)
}

func TestGitLabCommentOnAMergeRequestUsesItsNotesThread(t *testing.T) {
	server := newChServer(t, 201, `{"id":41,"body":"hola"}`)
	_, gitLab := chIntegrations(t, server)

	result, err := gitLab.Execute(context.Background(), "comment",
		json.RawMessage(`{"project":"acme/app","kind":"merge_request","number":3,"body":"hola"}`))

	require.NoError(t, err)
	require.JSONEq(t, `{"id":41,"kind":"merge_request","number":3}`, result)
	require.Equal(t, "/api/v4/projects/acme%2Fapp/merge_requests/3/notes", server.seen()[0].uri)
}

func TestGitLabCommentResourceNamesTheMergeRequestNumber(t *testing.T) {
	_, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))

	resource, err := gitLab.Resource("comment", json.RawMessage(`{"project":"grp/app","kind":"merge_request","number":3,"body":"x"}`))

	require.NoError(t, err)
	require.Equal(t, "grp/app/merge_request/3", resource)
}
