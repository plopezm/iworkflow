package tools

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// chainMux serves a chain of redirects: /a to /b, /b to /c, and /c answers.
func chainMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusTemporaryRedirect) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/c", http.StatusTemporaryRedirect) })
	mux.HandleFunc("/c", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("end of chain")) })
	return mux
}

// newWebServerEnv is newWebToolsEnv with a server of the test's own, recording every request it receives.
func newWebServerEnv(t *testing.T, state *fakeState, handler http.Handler) webTools {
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
	provider, err := NewWebTools(WebConfig{Guard: g, State: state}, serverOptions(server.Listener.Addr().String())...)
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

// answerUntilDone calls the tool and answers every permission it asks for, once, until the call finishes. It returns the
// answer and how many permissions were asked for. A call that keeps asking after maxAsks answers fails the test.
func answerUntilDone(t *testing.T, ctx context.Context, call func() (string, error), g *guard.Guard, decision guard.Decision, maxAsks int) (string, int) {
	t.Helper()
	asks := 0
	for {
		out, err := call()
		if err == nil {
			return out, asks
		}
		var required *guard.PermissionRequiredError
		if !errors.As(err, &required) {
			t.Fatalf("the call failed with something other than a permission request: %v", err)
		}
		asks++
		if asks > maxAsks {
			t.Fatalf("the request keeps asking after %d answers: it never finishes", maxAsks)
		}
		require.NoError(t, g.Resolve(ctx, required.PendingID, decision, "user"))
	}
}

// TestOnceAllowedChainOfThreeRedirectsFinishes: /a redirects to /b and /b to /c. Each hop asks once, in order; the request
// finishes once the three answers are given, and the first URL is sent once per answer, never more.
func TestOnceAllowedChainOfThreeRedirectsFinishes(t *testing.T) {
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, chainMux())
	ctx := inSession("s1")
	start := env.baseURL + "/a"

	out, asks := answerUntilDone(t, ctx, func() (string, error) {
		return env.call(ctx, "GET", start, "")
	}, env.guard, guard.DecisionAllowOnce, 6)

	assert.Contains(t, out, "end of chain", "the request finished")
	assert.Equal(t, 3, asks, "one answer for the first URL and one for each redirect")
	assert.Equal(t, 3, countHits(env.log, "GET /a"), "the first URL was sent once per answer, and no more")
	assert.Equal(t, 1, countHits(env.log, "GET /c"), "the chain reached its end")
}

// The same chain for web_fetch, which shares the redirect rule.
func TestWebFetchChainOfThreeRedirectsFinishes(t *testing.T) {
	env := newWebServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, chainMux())
	ctx := inSession("s1")
	start := env.baseURL + "/a"

	out, asks := answerUntilDone(t, ctx, func() (string, error) {
		return env.call(ctx, "web_fetch", map[string]any{"url": start})
	}, env.guard, guard.DecisionAllowOnce, 6)

	assert.Contains(t, out, "end of chain")
	assert.Equal(t, 3, asks)
	assert.Equal(t, 3, countHits(env.log, "GET /a"))
}

// Parallel retries of a stopped request, whose redirect was allowed always, send the once-allowed first URL once: only one of
// them takes the escrow, and the others ask again without sending.
func TestParallelRetriesResendTheFirstURLOnce(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/c", http.StatusTemporaryRedirect) })
	mux.HandleFunc("/c", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("end")) })
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, mux)
	ctx := inSession("s1")
	start := env.baseURL + "/a"

	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	hop := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowAlways, "user"))
	require.Equal(t, 1, countHits(env.log, "GET /a"))

	var wg sync.WaitGroup
	var finished atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := env.call(ctx, "GET", start, ""); err == nil {
				finished.Add(1)
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, int64(1), finished.Load(), "exactly one retry finished")
	assert.Equal(t, 2, countHits(env.log, "GET /a"), "the first URL was resent once, for the one answer it had")
}

// The same parallel case for web_fetch.
func TestParallelWebFetchRetriesResendTheFirstURLOnce(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/c", http.StatusTemporaryRedirect) })
	mux.HandleFunc("/c", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("end")) })
	env := newWebServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, mux)
	ctx := inSession("s1")
	start := env.baseURL + "/a"
	args := map[string]any{"url": start}

	id := pendingOf(t, mustErr(env.call(ctx, "web_fetch", args)))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	hop := pendingOf(t, mustErr(env.call(ctx, "web_fetch", args)))
	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowAlways, "user"))

	var wg sync.WaitGroup
	var finished atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := env.call(ctx, "web_fetch", args); err == nil {
				finished.Add(1)
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, int64(1), finished.Load())
	assert.Equal(t, 2, countHits(env.log, "GET /a"))
}

// An escrow belongs to one request. A call with another header (or another start address) never uses it: it asks, and sends
// nothing. The escrowed request keeps its own answers and finishes with them.
func TestEscrowIsUsableOnlyByTheSameRequest(t *testing.T) {
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, chainMux())
	ctx := inSession("s1")
	start := env.baseURL + "/a"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	hop := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))
	require.Equal(t, 1, countHits(env.log, "GET /a"))

	other := map[string]any{"method": "GET", "url": start, "headers": map[string]any{"Accept": "text/plain"}}
	_, err := env.callWith(ctx, other)
	pendingOf(t, err)
	_, err = env.call(ctx, "GET", env.baseURL+"/c", "")
	pendingOf(t, err)
	assert.Equal(t, 1, countHits(env.log, "GET /a"), "another request sends nothing with the escrow")

	// The escrowed request itself: its approved redirect is passed, and it asks for the next one only.
	next := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	assert.Equal(t, 2, countHits(env.log, "GET /a"))
	require.NoError(t, env.guard.Resolve(ctx, next, guard.DecisionAllowOnce, "user"))
	out, err := env.call(ctx, "GET", start, "")
	require.NoError(t, err)
	assert.Contains(t, out, "end of chain", "the escrowed request finishes with its answers")
}
