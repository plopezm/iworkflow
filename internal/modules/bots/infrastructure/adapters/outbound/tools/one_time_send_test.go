package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
)

// newServerEnv is newWriteEnv with a server of the test's own. Every request the server receives is recorded in the log.
func newServerEnv(t *testing.T, state *fakeState, handler http.Handler) writeEnv {
	t.Helper()
	log := &hitLog{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.add(r.Method + " " + r.URL.Path)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	store, err := guard.NewMemoryStore(httpWriteClock{}, &httpWriteIDs{})
	require.NoError(t, err)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return t.TempDir(), nil },
		Store: store, Auditor: guard.NewMemoryAuditor(), Clock: httpWriteClock{},
	})
	require.NoError(t, err)
	provider, err := NewHTTPTools(HTTPConfig{Guard: g, State: state}, serverOptions(server.Listener.Addr().String())...)
	require.NoError(t, err)
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work/b1",
		Toolsets: []models.Toolset{models.ToolHTTP},
	})
	require.NoError(t, err)
	offered := provider(bot)
	require.Len(t, offered, 1)
	return writeEnv{tool: offered[0], guard: g, store: store, log: log, baseURL: "http://" + testHost}
}

// countHits counts the requests of the log that name the method and path.
func countHits(log *hitLog, request string) int {
	n := 0
	for _, hit := range log.list() {
		if hit == request {
			n++
		}
	}
	return n
}

// TestConcurrentCallsSendAOneTimeRequestOnce: eight calls at once under one one-time answer send the request once. Only one call
// claims the answer; the others are asked again and send nothing.
func TestConcurrentCallsSendAOneTimeRequestOnce(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	ctx := inSession("s1")
	target := env.baseURL + "/items"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", target, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	var wg sync.WaitGroup
	var sent atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := env.call(ctx, "GET", target, ""); err == nil {
				sent.Add(1)
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, int64(1), sent.Load(), "exactly one call got the answer")
	assert.Equal(t, 1, countHits(env.log, "GET /items"), "the request reached the server once")
}

// TestADroppedConnectionDoesNotGiveTheAnswerBack: the request reached the server and the connection dropped before the answer.
// The answer was spent; the next call asks again and sends nothing.
func TestADroppedConnectionDoesNotGiveTheAnswerBack(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/drop", func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, mux)
	ctx := inSession("s1")
	target := env.baseURL + "/drop"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", target, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	_, err := env.call(ctx, "GET", target, "")
	require.Error(t, err, "the connection dropped")
	_, err = env.call(ctx, "GET", target, "")

	pendingOf(t, err)
	assert.Equal(t, 1, countHits(env.log, "GET /drop"), "the dropped request is not sent again on the same answer")
}

// TestARedirectThatNeedsAnswerKeepsTheFirstURLFromBeingSentAgain: the first URL redirects to an address that needs its own
// answer. Its retry sends nothing before that answer is given; once it is given, the first URL is sent once more and the
// request finishes.
func TestARedirectThatNeedsAnswerKeepsTheFirstURLFromBeingSentAgain(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/r", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/n/fixed", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/n/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, mux)
	ctx := inSession("s1")
	start := env.baseURL + "/r"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	_, err := env.call(ctx, "GET", start, "")
	hop := pendingOf(t, err)
	require.Equal(t, 1, countHits(env.log, "GET /r"))

	_, err = env.call(ctx, "GET", start, "")
	pendingOf(t, err)
	assert.Equal(t, 1, countHits(env.log, "GET /r"), "without an answer for the redirect, the first URL is not sent again")

	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))
	out, err := env.call(ctx, "GET", start, "")
	require.NoError(t, err, "with the redirect answered, the request finishes")
	assert.Contains(t, out, "HTTP 200")
	assert.Equal(t, 2, countHits(env.log, "GET /r"), "the first URL is sent once more, for that answer")
}

// TestAServerThatRedirectsToANewAddressEachTimeGetsOneHitPerAnswer: every attempt is redirected to an address the conversation
// has not seen. Each attempt needs its own answer, so the first URL gets exactly one hit per answer, and none without one.
func TestAServerThatRedirectsToANewAddressEachTimeGetsOneHitPerAnswer(t *testing.T) {
	var redirects atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/r", func(w http.ResponseWriter, r *http.Request) {
		n := redirects.Add(1)
		http.Redirect(w, r, "/n/"+strings.Repeat("x", int(n)), http.StatusTemporaryRedirect)
	})
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, mux)
	ctx := inSession("s1")
	start := env.baseURL + "/r"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	for answers := 1; answers <= 3; answers++ {
		_, err := env.call(ctx, "GET", start, "")
		hop := pendingOf(t, err)
		_, err = env.call(ctx, "GET", start, "")
		pendingOf(t, err)
		require.Equal(t, answers, countHits(env.log, "GET /r"), "one hit for the answers given so far, none for the repeats")
		require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))
	}
}

// TestWebFetchRedirectKeepsTheFirstURLFromBeingSentAgain: the same rule for web_fetch. Its retry sends nothing before the
// redirect's answer, and once it is given the page is fetched.
func TestWebFetchRedirectKeepsTheFirstURLFromBeingSentAgain(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWebToolsEnv(t, state, nil)
	ctx := inSession("s1")
	start := env.baseURL + "/r"
	id := pendingOf(t, mustErr(env.call(ctx, "web_fetch", map[string]any{"url": start})))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	_, err := env.call(ctx, "web_fetch", map[string]any{"url": start})
	hop := pendingOf(t, err)
	require.Equal(t, 1, countHits(env.log, "GET /r"))

	_, err = env.call(ctx, "web_fetch", map[string]any{"url": start})
	pendingOf(t, err)
	assert.Equal(t, 1, countHits(env.log, "GET /r"), "without an answer for the redirect, the first URL is not sent again")

	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))
	out, err := env.call(ctx, "web_fetch", map[string]any{"url": start})
	require.NoError(t, err, "with the redirect answered, the page is fetched")
	assert.Contains(t, out, "ok")
	assert.Equal(t, 2, countHits(env.log, "GET /r"))
}
