package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fakeSearch returns fixed results.
type fakeSearch struct{ results []outbound.SearchResult }

func (f fakeSearch) Search(context.Context, string, int) ([]outbound.SearchResult, error) {
	return f.results, nil
}

// webTools is web_fetch and web_search of bot b1 on the test server, with a guard and a web state.
type webTools struct {
	tools   map[string]outbound.Tool
	guard   *guard.Guard
	log     *hitLog
	baseURL string
}

// newWebToolsEnv builds the web tools. The state is the one the conversations see; search may be nil.
func newWebToolsEnv(t *testing.T, state *fakeState, search outbound.SearchProvider) webTools {
	t.Helper()
	log := &hitLog{}
	serverAddr := writeServer(t, log)
	store, err := guard.NewMemoryStore(httpWriteClock{}, &httpWriteIDs{})
	require.NoError(t, err)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return t.TempDir(), nil },
		Store: store, Auditor: guard.NewMemoryAuditor(), Clock: httpWriteClock{},
	})
	require.NoError(t, err)
	provider, err := NewWebTools(WebConfig{Guard: g, State: state, Search: search}, serverOptions(serverAddr)...)
	require.NoError(t, err)
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work/b1",
		Toolsets: []models.Toolset{models.ToolWeb},
	})
	require.NoError(t, err)
	byName := map[string]outbound.Tool{}
	for _, tool := range provider(bot) {
		byName[tool.Name()] = tool
	}
	return webTools{tools: byName, guard: g, log: log, baseURL: "http://" + testHost}
}

// call runs a web tool by name with the arguments, in the given context.
func (w webTools) call(ctx context.Context, name string, args map[string]any) (string, error) {
	raw, _ := json.Marshal(args)
	return w.tools[name].Execute(ctx, raw)
}

// TestAddressesOfSearchResultsAreRecordedAsSeen: the results of a search are seen by the conversation, and only them.
func TestAddressesOfSearchResultsAreRecordedAsSeen(t *testing.T) {
	state := &fakeState{marked: map[string]bool{}}
	search := fakeSearch{results: []outbound.SearchResult{{Title: "News", URL: "https://news.example.com/a?x=1", Snippet: "s"}}}
	env := newWebToolsEnv(t, state, search)

	_, err := env.call(inSession("s1"), "web_search", map[string]any{"query": "news"})

	require.NoError(t, err)
	assert.Equal(t, [][]string{{"https://news.example.com/a?x=1"}}, state.recorded)
}

// TestSeenSearchResultOpensFreely: after the search, the conversation may fetch an address of its results without asking.
func TestSeenSearchResultOpensFreely(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWebToolsEnv(t, state, nil)
	addr := env.baseURL + "/items"
	state.seen = map[string]bool{"s1|" + addr: true}

	_, err := env.call(inSession("s1"), "web_fetch", map[string]any{"url": addr})

	require.NoError(t, err)
	assert.Equal(t, []string{"GET /items"}, env.log.list())
}

// TestWebSearchItselfIsNotGated: web_search is unchanged: after a web read it runs without asking.
func TestWebSearchItselfIsNotGated(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	search := fakeSearch{results: []outbound.SearchResult{{Title: "T", URL: "https://news.example.com/a", Snippet: "s"}}}
	env := newWebToolsEnv(t, state, search)

	_, err := env.call(inSession("s1"), "web_search", map[string]any{"query": "news"})

	require.NoError(t, err)
}

// TestComposedURLWithQueryAsksAndSendsNothingWhenDenied: an address the model composes, with a query, was never seen: the
// fetch asks, and when the user denies it nothing is sent.
func TestComposedURLWithQueryAsksAndSendsNothingWhenDenied(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWebToolsEnv(t, state, nil)
	ctx := inSession("s1")
	composed := env.baseURL + "/search?q=secret-term"

	_, err := env.call(ctx, "web_fetch", map[string]any{"url": composed})
	id := pendingOf(t, err)
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionDeny, "user"))
	_, err = env.call(ctx, "web_fetch", map[string]any{"url": composed})

	assert.ErrorIs(t, err, guard.ErrDenied)
	assert.Empty(t, env.log.list(), "the composed address was never requested")
}

// TestComposedGETOfHTTPRequestAsks: the same rule for http_request.
func TestComposedGETOfHTTPRequestAsks(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})

	_, err := env.call(inSession("s1"), "GET", env.baseURL+"/search?q=x", "")

	pendingOf(t, err)
	assert.Empty(t, env.log.list())
}

// TestLinkFromAFetchedPageAsks: an address written in a page the bot fetched is not seen, so following it asks.
func TestLinkFromAFetchedPageAsks(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWebToolsEnv(t, state, nil)
	ctx := inSession("s1")
	state.seen = map[string]bool{"s1|" + env.baseURL + "/page": true}

	_, err := env.call(ctx, "web_fetch", map[string]any{"url": env.baseURL + "/page"})
	require.NoError(t, err)
	_, err = env.call(ctx, "web_fetch", map[string]any{"url": env.baseURL + "/next"})

	pendingOf(t, err)
	assert.Equal(t, []string{"GET /page"}, env.log.list(), "the link was not requested")
}

// TestRedirectToAnUnseenAddressAsks: a redirect from a seen address to one the conversation has not seen asks before the
// new address is requested.
func TestRedirectToAnUnseenAddressAsks(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWriteEnv(t, state)
	state.seen = map[string]bool{"s1|" + env.baseURL + "/r": true}

	_, err := env.call(inSession("s1"), "GET", env.baseURL+"/r", "")

	pendingOf(t, err)
	assert.Equal(t, []string{"GET /r"}, env.log.list(), "the redirect target was not requested")
}

// TestRedirectToASeenAddressFollows: a redirect to an address the conversation has seen is followed.
func TestRedirectToASeenAddressFollows(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWriteEnv(t, state)
	state.seen = map[string]bool{"s1|" + env.baseURL + "/r": true, "s1|" + env.baseURL + "/other": true}

	out, err := env.call(inSession("s1"), "GET", env.baseURL+"/r", "")

	require.NoError(t, err)
	assert.Contains(t, out, "HTTP 200")
	assert.Equal(t, []string{"GET /r", "GET /other"}, env.log.list())
}

// TestSeenAddressStillAsksForAWrite: seeing an address never permits a data-changing request to it.
func TestSeenAddressStillAsksForAWrite(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWriteEnv(t, state)
	addr := env.baseURL + "/items"
	state.seen = map[string]bool{"s1|" + addr: true}

	_, err := env.call(inSession("s1"), "POST", addr, "x")

	pendingOf(t, err)
	assert.Empty(t, env.log.list())
}

// TestUnseenAddressIsJudgedByTheGuardNotTheState: a failed check of the seen addresses sends nothing (fail closed).
func TestUnseenCheckFailureSendsNothing(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}, failErr: errors.New("bot file is locked")}
	env := newWebToolsEnv(t, state, nil)

	_, err := env.call(inSession("s1"), "web_fetch", map[string]any{"url": env.baseURL + "/items"})

	require.Error(t, err)
	assert.Empty(t, env.log.list())
}

// TestRedirectOfWebFetchToAnUnseenAddressAsks: the same rule for the redirects of web_fetch.
func TestRedirectOfWebFetchToAnUnseenAddressAsks(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWebToolsEnv(t, state, nil)
	state.seen = map[string]bool{"s1|" + env.baseURL + "/r": true}

	_, err := env.call(inSession("s1"), "web_fetch", map[string]any{"url": env.baseURL + "/r"})

	pendingOf(t, err)
	assert.Equal(t, []string{"GET /r"}, env.log.list(), "the redirect target was not requested")
}

// TestSeenLookupErrorSendsNothing: a conversation that has read the web sends nothing to an address whose seen check fails:
// the check is not treated as "seen", and the request is refused.
func TestSeenLookupErrorSendsNothing(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}, seenErr: errors.New("bot file is locked")}
	env := newWebToolsEnv(t, state, nil)

	_, err := env.call(inSession("s1"), "web_fetch", map[string]any{"url": env.baseURL + "/items"})

	require.Error(t, err)
	assert.Empty(t, env.log.list())
}

// TestSeenLookupErrorSendsNothingForHTTPRequest: the same for http_request.
func TestSeenLookupErrorSendsNothingForHTTPRequest(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}, seenErr: errors.New("bot file is locked")}
	env := newWriteEnv(t, state)

	_, err := env.call(inSession("s1"), "GET", env.baseURL+"/items", "")

	require.Error(t, err)
	assert.Empty(t, env.log.list())
}
