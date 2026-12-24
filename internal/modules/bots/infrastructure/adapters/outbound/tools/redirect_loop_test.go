package tools

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// loopMux serves a page that redirects to itself: /loop answers 307 to /loop, every time.
func loopMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusTemporaryRedirect)
	})
	return mux
}

// TestUnmarkedWriteFollowsAtMostOneRedirect: a data-changing request in a conversation without web reads is not gated, but it
// is still a body sent once per address it reaches. A page that redirects to itself gets one follow, not the client's whole
// redirect budget of body sends.
func TestUnmarkedWriteFollowsAtMostOneRedirect(t *testing.T) {
	env := newServerEnv(t, &fakeState{marked: map[string]bool{}}, loopMux())

	_, _ = env.call(inSession("s1"), "POST", env.baseURL+"/loop", "payload")

	assert.LessOrEqual(t, countHits(env.log, "POST /loop"), 2, "the body is sent for the request and at most one redirect")
}

// TestMarkedWriteNeverFollowsARedirectToItself: in a marked conversation a granted write is never followed, so a page that
// redirects to itself gets exactly one send of the body.
func TestMarkedWriteNeverFollowsARedirectToItself(t *testing.T) {
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, loopMux())
	ctx := inSession("s1")
	target := env.baseURL + "/loop"
	id := pendingOf(t, mustErr(env.call(ctx, "POST", target, "payload")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowAlways, "user"))

	out, err := env.call(ctx, "POST", target, "payload")

	require.NoError(t, err)
	assert.Contains(t, out, "HTTP 307")
	assert.Equal(t, 1, countHits(env.log, "POST /loop"), "the granted write is sent once")
}

// TestOnceApprovedReadIsSentOncePerApproval: a read whose redirect was approved once is followed once. The same redirect met
// again in the same request (a page that redirects to itself) asks again and sends nothing.
func TestOnceApprovedReadIsSentOncePerApproval(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusTemporaryRedirect) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusTemporaryRedirect) })
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, mux)
	ctx := inSession("s1")
	start := env.baseURL + "/a"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	hop := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))

	_, err := env.call(ctx, "GET", start, "")

	pendingOf(t, err)
	assert.Equal(t, 1, countHits(env.log, "GET /b"), "one approval sent /b once; the repeat asked again")
}

// TestRevokedAlwaysRedirectIsAskedAgainOnRetry: a redirect allowed always is passed on the retry, and it is not remembered in
// the escrow's approved list: revoking it is honoured on the next retry.
func TestRevokedAlwaysRedirectIsAskedAgainOnRetry(t *testing.T) {
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, chainMux())
	ctx := inSession("s1")
	start := env.baseURL + "/a"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	bHop := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, bHop, guard.DecisionAllowAlways, "user"))
	cHop := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, cHop, guard.DecisionAllowOnce, "user"))

	bTarget := guard.HTTPRequestTarget("GET", env.baseURL+"/b", "", "", nil)
	grant, found, err := env.store.Find(context.Background(), "b1", guard.ActionHTTPRequest, bTarget)
	require.NoError(t, err)
	require.True(t, found, "the always answer for /b is stored")
	require.NoError(t, env.guard.Revoke(ctx, grant.ID, "user"))
	hitsBefore := countHits(env.log, "GET /b")

	_, err = env.call(ctx, "GET", start, "")

	pendingOf(t, err)
	assert.Equal(t, hitsBefore, countHits(env.log, "GET /b"), "the revoked redirect was not followed on the retry")
}
