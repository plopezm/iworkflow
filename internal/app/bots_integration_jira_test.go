package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	jirapersistence "iworkflow/internal/modules/jira/infrastructure/adapters/outbound/persistence"
	jiradi "iworkflow/internal/modules/jira/infrastructure/di"
)

const botJiraToken = "tok-app-secret"

// botJiraStubRequest is one request the stub Jira server got.
type botJiraStubRequest struct {
	method        string
	path          string
	query         string
	authorization string
	body          string
}

// botJiraStub is an httptest Jira server that records the requests and answers the REST v2 paths the actions use.
type botJiraStub struct {
	server      *httptest.Server
	mu          sync.Mutex
	requests    []botJiraStubRequest
	description string
}

func newBotJiraStub(t *testing.T) *botJiraStub {
	t.Helper()
	stub := &botJiraStub{}
	stub.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		raw, _ := io.ReadAll(request.Body)
		stub.mu.Lock()
		stub.requests = append(stub.requests, botJiraStubRequest{
			method:        request.Method,
			path:          request.URL.Path,
			query:         request.URL.RawQuery,
			authorization: request.Header.Get("Authorization"),
			body:          string(raw),
		})
		stub.mu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		switch {
		case request.URL.Path == "/rest/api/2/field":
			_, _ = writer.Write([]byte(`[]`))
		case request.URL.Path == "/rest/api/2/search":
			_, _ = writer.Write([]byte(`{"startAt":0,"total":1,"issues":[{"key":"PROJ-1","fields":{"summary":"Login roto",` +
				`"status":{"name":"To Do"},"issuetype":{"name":"Bug"},"labels":[],"updated":"2024-05-01T10:00:00.000+0000"}}]}`))
		case request.URL.Path == "/rest/api/2/issue" && request.Method == http.MethodPost:
			writer.WriteHeader(http.StatusCreated)
			_, _ = writer.Write([]byte(`{"id":"1","key":"NEW-1"}`))
		case strings.HasSuffix(request.URL.Path, "/comment"):
			writer.WriteHeader(http.StatusCreated)
		case strings.HasSuffix(request.URL.Path, "/transitions"):
			writer.WriteHeader(http.StatusNoContent)
		case request.Method == http.MethodGet && request.URL.Path == "/rest/api/2/issue/PROJ-9":
			issue, _ := json.Marshal(map[string]any{"key": "PROJ-9", "fields": map[string]any{
				"summary": "Read me", "status": map[string]any{"name": "To Do"}, "issuetype": map[string]any{"name": "Bug"},
				"labels": []string{}, "description": stub.description, "updated": "2024-05-01T10:00:00.000+0000",
			}})
			_, _ = writer.Write(issue)
		default:
			writer.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *botJiraStub) seen() []botJiraStubRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]botJiraStubRequest(nil), s.requests...)
}

// botJiraIntegration builds the adapter over the real jira module. When baseURL is set, a connection to it is stored.
func botJiraIntegration(t *testing.T, baseURL string) botsoutbound.Integration {
	t.Helper()
	db := dbtest.New(t)
	if baseURL != "" {
		connection, err := jiramodels.NewConnection(baseURL, botJiraToken, false)
		require.NoError(t, err)
		require.NoError(t, jirapersistence.NewConnectionRepository(db, time.Now).Save(context.Background(), connection))
	}
	return newJiraBotIntegration(jiradi.NewModule(jiradi.Deps{DB: db}))
}

func TestJiraBotIntegrationDeclaresItsActionsAndTheirAccess(t *testing.T) {
	t.Parallel()
	integration := botJiraIntegration(t, "")

	assert.Equal(t, "jira", integration.ID())
	assert.Equal(t, "Jira", integration.Name())
	configured, err := integration.Configured(context.Background())
	require.NoError(t, err)
	assert.False(t, configured)
	access := map[string]botsmodels.IntegrationAccess{}
	for _, action := range integration.Actions() {
		access[action.Name()] = action.Access()
	}
	assert.Equal(t, map[string]botsmodels.IntegrationAccess{
		"search_issues":    botsmodels.AccessRead,
		"read_issue":       botsmodels.AccessRead,
		"list_transitions": botsmodels.AccessRead,
		"comment_issue":    botsmodels.AccessWrite,
		"create_issue":     botsmodels.AccessWrite,
		"transition_issue": botsmodels.AccessWrite,
	}, access)
}

func TestJiraBotIntegrationWithoutAConnectionIsNotConfiguredAndRunsNothing(t *testing.T) {
	t.Parallel()
	integration := botJiraIntegration(t, "")

	secrets, err := integration.Secrets(context.Background())
	require.NoError(t, err)
	assert.Empty(t, secrets)
	_, err = integration.Execute(context.Background(), "search_issues", json.RawMessage(`{"jql":"project = PROJ"}`))
	assert.True(t, errors.Is(err, jiraerrors.NotConfigured()))
}

// The token is the only secret: the tool removes it from every result and error, so it must be listed.
func TestJiraBotIntegrationSecretsIsTheToken(t *testing.T) {
	t.Parallel()
	integration := botJiraIntegration(t, "https://jira.example.test")

	configured, err := integration.Configured(context.Background())
	require.NoError(t, err)
	assert.True(t, configured)
	secrets, err := integration.Secrets(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{botJiraToken}, secrets)
}

// The resource names the object a write touches, so an "always" grant covers that project or issue only, and it follows the
// scope grammar of the gate.
func TestJiraBotIntegrationResourceNamesTheTargetOfEachWrite(t *testing.T) {
	t.Parallel()
	integration := botJiraIntegration(t, "https://jira.example.test")
	tests := []struct {
		name     string
		action   string
		args     string
		resource string
	}{
		{name: "comment targets the issue", action: "comment_issue", args: `{"key":"PROJ-7","body":"hola"}`, resource: "PROJ-7"},
		{name: "transition targets the issue", action: "transition_issue", args: `{"key":"PROJ-7","transition_id":"31"}`, resource: "PROJ-7"},
		{name: "create targets the normalised project", action: "create_issue", args: `{"project_key":"proj","issue_type":"Task","summary":"x"}`, resource: "PROJ"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resource, err := integration.Resource(tc.action, json.RawMessage(tc.args))
			require.NoError(t, err)
			assert.Equal(t, tc.resource, resource)
			_, err = guard.ToolRequestTarget("integrations:jira."+tc.action+":"+resource, json.RawMessage(tc.args))
			assert.NoError(t, err)
		})
	}
}

func TestJiraBotIntegrationResourceRefusesAnInvalidTarget(t *testing.T) {
	t.Parallel()
	integration := botJiraIntegration(t, "https://jira.example.test")
	for _, tc := range []struct{ action, args string }{
		{action: "comment_issue", args: `{"key":"proj","body":"x"}`},
		{action: "comment_issue", args: `{"key":"PROJ-1:2","body":"x"}`},
		{action: "create_issue", args: `{"project_key":"P:X","issue_type":"Task","summary":"x"}`},
		{action: "delete_issue", args: `{"key":"PROJ-1"}`},
	} {
		_, err := integration.Resource(tc.action, json.RawMessage(tc.args))
		assert.Error(t, err, tc.action+" "+tc.args)
	}
}

func TestJiraBotIntegrationSummaryHeadlinesTheWrite(t *testing.T) {
	t.Parallel()
	integration := botJiraIntegration(t, "https://jira.example.test")

	summary, err := integration.Summary("comment_issue", json.RawMessage(`{"key":"PROJ-7","body":"hola"}`))

	require.NoError(t, err)
	assert.Equal(t, "Comment on PROJ-7", summary)
}

// A search runs one window on the Jira API with the bearer token, and the answer never carries the token.
func TestJiraBotIntegrationSearchReadsOneWindowAndHidesTheToken(t *testing.T) {
	t.Parallel()
	stub := newBotJiraStub(t)
	integration := botJiraIntegration(t, stub.server.URL)

	output, err := integration.Execute(context.Background(), "search_issues", json.RawMessage(`{"jql":"project = PROJ","max_results":5}`))

	require.NoError(t, err)
	assert.NotContains(t, output, botJiraToken)
	var page struct {
		Issues []struct {
			Key string `json:"key"`
		} `json:"issues"`
		Total   int  `json:"total"`
		HasMore bool `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal([]byte(output), &page))
	require.Len(t, page.Issues, 1)
	assert.Equal(t, "PROJ-1", page.Issues[0].Key)
	assert.Equal(t, 1, page.Total)
	assert.False(t, page.HasMore)
	var search botJiraStubRequest
	for _, request := range stub.seen() {
		if request.path == "/rest/api/2/search" {
			search = request
		}
	}
	assert.Contains(t, search.query, "maxResults=5")
	assert.Contains(t, search.query, "startAt=0")
	assert.Equal(t, "Bearer "+botJiraToken, search.authorization)
}

// The description of a read is scrubbed before it is cut: a token that straddles the 4000-character cut leaves no part of itself
// in the answer.
func TestJiraBotIntegrationReadScrubsTheTokenBeforeItCutsTheDescription(t *testing.T) {
	t.Parallel()
	stub := newBotJiraStub(t)
	stub.description = strings.Repeat("a", 3995) + botJiraToken + " fin"
	integration := botJiraIntegration(t, stub.server.URL)

	output, err := integration.Execute(context.Background(), "read_issue", json.RawMessage(`{"key":"PROJ-9"}`))

	require.NoError(t, err)
	assert.NotContains(t, output, "tok", "no part of the token survives the cut")
	var read struct {
		DescriptionCut bool `json:"description_cut"`
	}
	require.NoError(t, json.Unmarshal([]byte(output), &read))
	assert.True(t, read.DescriptionCut, "the description is cut")
}

// An invalid key or project is refused with its reason, before any request: the reason names the expected form.
func TestJiraBotIntegrationRefusesAnInvalidKeyWithItsReasonAndSendsNothing(t *testing.T) {
	t.Parallel()
	stub := newBotJiraStub(t)
	integration := botJiraIntegration(t, stub.server.URL)

	_, err := integration.Execute(context.Background(), "read_issue", json.RawMessage(`{"key":"PROJ"}`))
	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.Contains(t, err.Error(), "PROJ-123")

	_, err = integration.Execute(context.Background(), "list_transitions", json.RawMessage(`{"key":"PROJ 1"}`))
	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.Contains(t, err.Error(), "PROJ-123")

	_, err = integration.Resource("comment_issue", json.RawMessage(`{"key":"PROJ-1:2","body":"x"}`))
	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.Contains(t, err.Error(), "PROJ-123")

	_, err = integration.Resource("create_issue", json.RawMessage(`{"project_key":"1PROJ","issue_type":"Task","summary":"x"}`))
	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.Contains(t, err.Error(), "la clave del proyecto")

	assert.Empty(t, stub.seen(), "nothing reached Jira")
}

// Creating an issue posts the normalised project and the type the caller named, and returns the new key.
func TestJiraBotIntegrationCreateIssuePostsTheIssue(t *testing.T) {
	t.Parallel()
	stub := newBotJiraStub(t)
	integration := botJiraIntegration(t, stub.server.URL)

	output, err := integration.Execute(context.Background(), "create_issue",
		json.RawMessage(`{"project_key":"new","issue_type":"Task","summary":"Hola"}`))

	require.NoError(t, err)
	assert.Contains(t, output, "NEW-1")
	assert.NotContains(t, output, botJiraToken)
	posts := stub.seen()
	require.Len(t, posts, 1)
	assert.Equal(t, http.MethodPost, posts[0].method)
	assert.JSONEq(t, `{"fields":{"project":{"key":"NEW"},"issuetype":{"name":"Task"},"summary":"Hola"}}`, posts[0].body)
}

func TestJiraBotIntegrationCommentAndTransitionReachTheIssue(t *testing.T) {
	t.Parallel()
	stub := newBotJiraStub(t)
	integration := botJiraIntegration(t, stub.server.URL)

	_, err := integration.Execute(context.Background(), "comment_issue", json.RawMessage(`{"key":"PROJ-7","body":"hola"}`))
	require.NoError(t, err)
	_, err = integration.Execute(context.Background(), "transition_issue", json.RawMessage(`{"key":"PROJ-7","transition_id":"31"}`))
	require.NoError(t, err)

	requests := stub.seen()
	require.Len(t, requests, 2)
	assert.Equal(t, "/rest/api/2/issue/PROJ-7/comment", requests[0].path)
	assert.JSONEq(t, `{"body":"hola"}`, requests[0].body)
	assert.Equal(t, "/rest/api/2/issue/PROJ-7/transitions", requests[1].path)
	assert.JSONEq(t, `{"transition":{"id":"31"}}`, requests[1].body)
}

func TestJiraBotIntegrationRefusesAnUnknownAction(t *testing.T) {
	t.Parallel()
	stub := newBotJiraStub(t)
	integration := botJiraIntegration(t, stub.server.URL)

	_, err := integration.Execute(context.Background(), "delete_issue", json.RawMessage(`{"key":"PROJ-1"}`))

	require.Error(t, err)
	assert.Empty(t, stub.seen())
}
