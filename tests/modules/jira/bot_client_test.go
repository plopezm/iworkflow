package jira_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/domain/models"
)

// botRequest is one request a bot-facing test server got.
type botRequest struct {
	host          string
	method        string
	path          string
	query         url.Values
	authorization string
	body          string
}

// botServer records the requests of one httptest server and answers them with answer.
type botServer struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []botRequest
}

func newBotServer(t *testing.T, answer func(writer http.ResponseWriter, request *http.Request, server *botServer)) *botServer {
	t.Helper()
	fake := &botServer{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		raw, _ := io.ReadAll(request.Body)
		fake.mu.Lock()
		fake.requests = append(fake.requests, botRequest{
			host:          request.Host,
			method:        request.Method,
			path:          request.URL.Path,
			query:         request.URL.Query(),
			authorization: request.Header.Get("Authorization"),
			body:          string(raw),
		})
		fake.mu.Unlock()
		answer(writer, request, fake)
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (s *botServer) seen() []botRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]botRequest(nil), s.requests...)
}

func botConnection(t *testing.T, baseURL string) models.Connection {
	t.Helper()
	connection, err := models.NewConnection(baseURL, testToken, false)
	require.NoError(t, err)
	return connection
}

// The bot reads one window of a search: the caller's start and size reach Jira, and the answer says how many issues
// exist, so the next window can be asked for.
func TestSearchPageSendsTheWindowAndReportsTheTotal(t *testing.T) {
	t.Parallel()
	fake := newBotServer(t, func(writer http.ResponseWriter, request *http.Request, _ *botServer) {
		switch request.URL.Path {
		case "/rest/api/2/field":
			_, _ = writer.Write([]byte(`[]`))
		case "/rest/api/2/search":
			_, _ = writer.Write([]byte(`{"startAt":2,"total":5,"issues":[` + botIssueJSON("PROJ-3") + `,` + botIssueJSON("PROJ-4") + `]}`))
		default:
			writer.WriteHeader(http.StatusTeapot)
		}
	})
	connection := botConnection(t, fake.server.URL)

	page, err := newClient().SearchPage(t.Context(), connection, "project = PROJ", 2, 2)

	require.NoError(t, err)
	require.Len(t, page.Issues, 2)
	assert.Equal(t, "PROJ-3", page.Issues[0].Key)
	assert.Equal(t, 2, page.StartAt)
	assert.Equal(t, 5, page.Total)
	assert.Equal(t, 4, page.NextStartAt)
	assert.True(t, page.HasMore())
	searches := searchRequests(fake.seen())
	require.Len(t, searches, 1)
	assert.Equal(t, "project = PROJ", searches[0].query.Get("jql"))
	assert.Equal(t, "2", searches[0].query.Get("startAt"))
	assert.Equal(t, "2", searches[0].query.Get("maxResults"))
	assert.Equal(t, "Bearer "+testToken, searches[0].authorization)
}

// The issue is created in the project and type the caller names, and its key comes back. An answer without a key is an
// error, because the caller could not tell which issue was created.
func TestCreateIssuePostsTheFieldsAndReturnsTheKey(t *testing.T) {
	t.Parallel()
	fake := newBotServer(t, func(writer http.ResponseWriter, request *http.Request, _ *botServer) {
		if request.URL.Path == "/rest/api/2/issue" && request.Method == http.MethodPost {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusCreated)
			_, _ = writer.Write([]byte(`{"id":"10001","key":"PROJ-42"}`))
			return
		}
		writer.WriteHeader(http.StatusTeapot)
	})
	connection := botConnection(t, fake.server.URL)
	draft, err := models.NewIssueDraft("PROJ", "Task", "Revisar login", "Detalle")
	require.NoError(t, err)

	key, err := newClient().CreateIssue(t.Context(), connection, draft)

	require.NoError(t, err)
	assert.Equal(t, "PROJ-42", key)
	posts := fake.seen()
	require.Len(t, posts, 1)
	assert.Equal(t, "Bearer "+testToken, posts[0].authorization)
	assert.JSONEq(t, `{"fields":{"project":{"key":"PROJ"},"issuetype":{"name":"Task"},"summary":"Revisar login","description":"Detalle"}}`, posts[0].body)
}

func TestCreateIssueWithoutKeyInTheAnswerIsAnError(t *testing.T) {
	t.Parallel()
	fake := newBotServer(t, func(writer http.ResponseWriter, _ *http.Request, _ *botServer) {
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(`{"id":"10001"}`))
	})
	connection := botConnection(t, fake.server.URL)
	draft, err := models.NewIssueDraft("PROJ", "Task", "x", "")
	require.NoError(t, err)

	key, err := newClient().CreateIssue(t.Context(), connection, draft)

	require.Error(t, err)
	assert.Empty(t, key)
}

// The token goes only to the server the user configured. A redirect to another host must not carry it.
func TestSearchPageDoesNotSendTheTokenToAnotherHost(t *testing.T) {
	t.Parallel()
	other := newBotServer(t, func(writer http.ResponseWriter, _ *http.Request, _ *botServer) {
		_, _ = writer.Write([]byte(`{"startAt":0,"total":0,"issues":[]}`))
	})
	origin := newBotServer(t, func(writer http.ResponseWriter, request *http.Request, _ *botServer) {
		switch request.URL.Path {
		case "/rest/api/2/field":
			_, _ = writer.Write([]byte(`[]`))
		case "/rest/api/2/search":
			http.Redirect(writer, request, other.server.URL+"/rest/api/2/search", http.StatusFound)
		default:
			writer.WriteHeader(http.StatusTeapot)
		}
	})
	connection := botConnection(t, origin.server.URL)

	_, err := newClient().SearchPage(t.Context(), connection, "project = PROJ", 0, 10)

	require.NoError(t, err)
	foreign := other.seen()
	require.Len(t, foreign, 1)
	assert.Empty(t, foreign[0].authorization)
	assert.NotContains(t, foreign[0].authorization, testToken)
}

func searchRequests(all []botRequest) []botRequest {
	var found []botRequest
	for _, request := range all {
		if strings.HasSuffix(request.path, "/search") {
			found = append(found, request)
		}
	}
	return found
}

func botIssueJSON(key string) string {
	return `{"key":"` + key + `","fields":{"summary":"resumen","status":{"name":"To Do"},` +
		`"issuetype":{"name":"Task"},"labels":[],"updated":"2024-05-01T10:00:00.000+0000"}}`
}
