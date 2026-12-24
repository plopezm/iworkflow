package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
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

func TestGitLabRefusesTextThatGitLabWouldRunAsQuickActionsBeforePosting(t *testing.T) {
	cases := []struct {
		action string
		args   string
	}{
		{"comment", `{"project":"acme/app","kind":"merge_request","number":3,"body":"hola\n  /merge"}`},
		{"comment", `{"project":"acme/app","kind":"issue","number":3,"body":"/close"}`},
		{"create_issue", `{"project":"acme/app","title":"T","description":"ok\n\t/approve"}`},
		{"create_merge_request", `{"project":"acme/app","source_branch":"iwf/x","target_branch":"main","title":"T","description":" /merge"}`},
	}
	for _, tc := range cases {
		server := newChServer(t, 201, `{"id":41,"iid":12,"title":"T","state":"opened"}`)
		_, gitLab := chIntegrations(t, server)

		_, err := gitLab.Execute(context.Background(), tc.action, json.RawMessage(tc.args))

		require.ErrorIs(t, err, codeerrors.InvalidInput(""), tc.action)
		require.Empty(t, server.seen(), tc.action)
	}
}

func TestGitLabKeepsSlashesThatAreNotAtTheStartOfALine(t *testing.T) {
	server := newChServer(t, 201, `{"id":41,"body":"x"}`)
	_, gitLab := chIntegrations(t, server)

	_, err := gitLab.Execute(context.Background(), "comment",
		json.RawMessage(`{"project":"acme/app","kind":"issue","number":3,"body":"ver src/app.go y /merge\nrutas a/b"}`))

	require.NoError(t, err)
	require.Len(t, server.seen(), 1)
}

func TestGitLabCommentResourceNamesTheMergeRequestNumber(t *testing.T) {
	_, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))

	resource, err := gitLab.Resource("comment", json.RawMessage(`{"project":"grp/app","kind":"merge_request","number":3,"body":"x"}`))

	require.NoError(t, err)
	require.Equal(t, "grp/app/merge_request/3", resource)
}
