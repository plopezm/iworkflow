package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// hitLog records the requests a test server received, as "METHOD path".
type hitLog struct {
	mu   sync.Mutex
	hits []string
}

func (h *hitLog) add(hit string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hits = append(h.hits, hit)
}

func (h *hitLog) list() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.hits...)
}

// writeServer answers every request. /r answers 307 to /other, to test that a write is not followed to another URL.
func writeServer(t *testing.T, log *hitLog) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/r", func(w http.ResponseWriter, r *http.Request) {
		log.add(r.Method + " " + r.URL.Path)
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		log.add(r.Method + " " + r.URL.Path)
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><body><a href="http://`+testHost+`/next">next page</a></body></html>`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		log.add(r.Method + " " + r.URL.Path)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "ok")
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

// testHost is the name the bot requests. The network guard resolves it to a public address, which the test replaces
// with the test server through the dialer: the guard's checks run on the name and the address as in production.
const testHost string = "api.example.com"

// publicAddress is the address testHost resolves to in these tests: a routable address, which netguard lets through.
var publicAddress netip.Addr = netip.MustParseAddr("93.184.216.34")

// serverOptions routes testHost to the test server.
func serverOptions(serverAddr string) []netguard.Option {
	lookup := func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{publicAddress}, nil }
	dial := func(ctx context.Context, network string, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, serverAddr)
	}
	return []netguard.Option{netguard.WithLookup(lookup), netguard.WithDialer(dial)}
}

// httpWriteClock and httpWriteIDs are the guard's clock and identifiers in these tests.
type httpWriteClock struct{}

func (httpWriteClock) Now() time.Time { return time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC) }

type httpWriteIDs struct {
	mu sync.Mutex
	n  int
}

func (s *httpWriteIDs) NewID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return "id-" + strconv.Itoa(s.n)
}

// fakeState says which sessions read web content and which addresses they have seen; failErr makes every check fail.
type fakeState struct {
	marked   map[string]bool
	seen     map[string]bool
	failErr  error
	seenErr  error
	recorded [][]string
}

func (f *fakeState) Marked(_ context.Context, _ string, sessionID string) (bool, error) {
	if f.failErr != nil {
		return false, f.failErr
	}
	return f.marked[sessionID], nil
}

func (f *fakeState) Seen(_ context.Context, _ string, sessionID string, url string) (bool, error) {
	if f.failErr != nil {
		return false, f.failErr
	}
	if f.seenErr != nil {
		return false, f.seenErr
	}
	return f.seen[sessionID+"|"+url], nil
}

func (f *fakeState) RecordSeen(_ context.Context, _ string, sessionID string, urls []string) error {
	f.recorded = append(f.recorded, urls)
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	for _, url := range urls {
		f.seen[sessionID+"|"+url] = true
	}
	return nil
}

// writeEnv is the http_request tool of bot b1 with a guard, a server, and marks.
type writeEnv struct {
	tool    outbound.Tool
	guard   *guard.Guard
	store   *guard.MemoryStore
	log     *hitLog
	baseURL string
}

// newWriteEnv builds the tool. The sessions listed in marked have read web content.
func newWriteEnv(t *testing.T, state *fakeState) writeEnv {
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
	provider, err := NewHTTPTools(HTTPConfig{Guard: g, State: state}, serverOptions(serverAddr)...)
	require.NoError(t, err)
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work/b1",
		Toolsets: []models.Toolset{models.ToolHTTP},
	})
	require.NoError(t, err)
	tools := provider(bot)
	require.Len(t, tools, 1)
	return writeEnv{tool: tools[0], guard: g, store: store, log: log, baseURL: "http://" + testHost}
}

// inSession is the context of a call made by a run of the given session.
func inSession(session string) context.Context {
	return application.WithRunScope(context.Background(), application.RunScope{BotID: "b1", SessionID: session})
}

// call makes one http_request call with the given arguments.
func (e writeEnv) call(ctx context.Context, method string, target string, body string) (string, error) {
	args := map[string]any{"method": method, "url": target}
	if body != "" {
		args["body"] = body
	}
	raw, _ := json.Marshal(args)
	return e.tool.Execute(ctx, raw)
}

// pendingOf returns the pending request an error asks the user to decide.
func pendingOf(t *testing.T, err error) guard.PendingID {
	t.Helper()
	var required *guard.PermissionRequiredError
	require.True(t, errors.As(err, &required), "expected a permission request, got %v", err)
	return required.PendingID
}

// TestPostAfterAWebReadAsksBeforeAnythingIsSent: a write in a conversation that read the web waits for the user, and
// nothing reaches the server meanwhile.
func TestPostAfterAWebReadAsksBeforeAnythingIsSent(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	target := env.baseURL + "/items"

	_, err := env.call(inSession("s1"), "POST", target, "payload")

	pendingOf(t, err)
	assert.Empty(t, env.log.list(), "an unanswered request sends nothing")
}

// TestWriteInAConversationWithoutWebReadsIsUnchanged: the same call, in a conversation without web reads, is sent at once
// and asks nothing.
func TestWriteInAConversationWithoutWebReadsIsUnchanged(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{}})
	target := env.baseURL + "/items"

	out, err := env.call(inSession("s1"), "POST", target, "payload")

	require.NoError(t, err)
	assert.Contains(t, out, "HTTP 200")
	assert.Equal(t, []string{"POST /items"}, env.log.list())
	_, found, err := env.store.Pending(context.Background(), "b1", guard.ActionHTTPRequest, "POST "+target)
	require.NoError(t, err)
	assert.False(t, found, "no permission was asked")
}

// TestReadsOfSeenAddressesAreNotAskedAfterAWebRead: GET and HEAD to an address the conversation has seen go out as before,
// in a conversation that read the web.
func TestReadsOfSeenAddressesAreNotAskedAfterAWebRead(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWriteEnv(t, state)
	target := env.baseURL + "/items"
	state.seen = map[string]bool{"s1|" + target: true}

	_, err := env.call(inSession("s1"), "GET", target, "")
	require.NoError(t, err)
	_, err = env.call(inSession("s1"), "HEAD", target, "")
	require.NoError(t, err)

	assert.Equal(t, []string{"GET /items", "HEAD /items"}, env.log.list())
}

// TestAllowOnceSendsTheNextCallOnly: a one-time answer covers one request; the next one asks again.
func TestAllowOnceSendsTheNextCallOnly(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	target := env.baseURL + "/items"
	ctx := inSession("s1")

	id := pendingOf(t, mustErr(env.call(ctx, "POST", target, "one")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	_, err := env.call(ctx, "POST", target, "one")
	require.NoError(t, err)

	_, err = env.call(ctx, "POST", target, "two")
	pendingOf(t, err)
	assert.Equal(t, []string{"POST /items"}, env.log.list())
}

// TestAllowAlwaysCoversOnlyTheSameMethodAndURL: an always answer opens that exact method and URL. Another URL that extends
// it, and another method on the same URL, still ask.
func TestAllowAlwaysCoversOnlyTheSameMethodAndURL(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	target := env.baseURL + "/items"
	ctx := inSession("s1")

	id := pendingOf(t, mustErr(env.call(ctx, "POST", target, "one")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowAlways, "user"))

	_, err := env.call(ctx, "POST", target, "two")
	require.NoError(t, err)
	_, err = env.call(ctx, "POST", env.baseURL+"/items/2", "three")
	pendingOf(t, err)
	_, err = env.call(ctx, "PUT", target, "four")
	pendingOf(t, err)
	_, err = env.call(ctx, "DELETE", target, "")
	pendingOf(t, err)

	assert.Equal(t, []string{"POST /items"}, env.log.list())
}

// TestDenyAndNoAnswerSendNothing: a refusal is an error the model reads, and nothing is sent.
func TestDenyAndNoAnswerSendNothing(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	target := env.baseURL + "/items"
	ctx := inSession("s1")

	id := pendingOf(t, mustErr(env.call(ctx, "PATCH", target, "x")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionDeny, "user"))

	_, err := env.call(ctx, "PATCH", target, "x")
	assert.ErrorIs(t, err, guard.ErrDenied)
	assert.Empty(t, env.log.list())
}

// TestAnotherKindOfGrantDoesNotAuthorizeAWrite: a net grant for the same URL does not open a write to it.
func TestAnotherKindOfGrantDoesNotAuthorizeAWrite(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	target := env.baseURL + "/items"
	require.NoError(t, env.store.Save(context.Background(), guard.Grant{
		ID: "net-1", Actor: "b1", Action: guard.ActionNet, Target: target, DecidedBy: "user",
	}))

	_, err := env.call(inSession("s1"), "POST", target, "x")

	pendingOf(t, err)
	assert.Empty(t, env.log.list())
}

// TestCallsOutsideAConversationAreNotGated: a call with no conversation has no mark, so it goes out as it did before.
func TestCallsOutsideAConversationAreNotGated(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})

	_, err := env.call(context.Background(), "POST", env.baseURL+"/items", "x")

	require.NoError(t, err)
	assert.Equal(t, []string{"POST /items"}, env.log.list())
}

// TestWriteFailsClosedWhenTheMarkCannotBeRead: a failed check of the mark sends nothing.
func TestWriteFailsClosedWhenTheMarkCannotBeRead(t *testing.T) {
	env := newWriteEnv(t, &fakeState{failErr: errors.New("bot file is locked")})

	_, err := env.call(inSession("s1"), "POST", env.baseURL+"/items", "x")

	require.Error(t, err)
	assert.Empty(t, env.log.list())
}

// TestMarkedWriteIsNotFollowedToAnotherURL: a granted write that the server redirects is not sent to the new address: the
// 307 is the answer, and the new address asks for its own permission.
func TestMarkedWriteIsNotFollowedToAnotherURL(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	target := env.baseURL + "/r"
	ctx := inSession("s1")

	id := pendingOf(t, mustErr(env.call(ctx, "POST", target, "x")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowAlways, "user"))

	out, err := env.call(ctx, "POST", target, "x")

	require.NoError(t, err)
	assert.Contains(t, out, "HTTP 307")
	assert.Equal(t, []string{"POST /r"}, env.log.list(), "the redirected address was not requested")
}

// TestUnmarkedWriteStillFollowsSameHostRedirects: PRESERVE. A write in a conversation without web reads follows a 307 as
// it did before this change.
func TestUnmarkedWriteStillFollowsSameHostRedirects(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{}})

	_, err := env.call(inSession("s1"), "POST", env.baseURL+"/r", "x")

	require.NoError(t, err)
	assert.Equal(t, []string{"POST /r", "POST /other"}, env.log.list())
}

// mustErr returns the error of a call, so a test can pass it to a helper that expects the error.
func mustErr(_ string, err error) error {
	return err
}
