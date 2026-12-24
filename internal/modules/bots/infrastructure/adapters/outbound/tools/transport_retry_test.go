package tools

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// dropMux serves /a, which redirects to /b, and /b, whose connection is closed without an answer.
func dropMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusTemporaryRedirect) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	return mux
}

// TestDroppedRedirectHopIsSentOnceOnOneApproval: the redirect's connection is reused from the first address, and it drops. The
// transport must not repeat the GET on a new connection: the approval for the hop sends it once.
func TestDroppedRedirectHopIsSentOnceOnOneApproval(t *testing.T) {
	env := newServerEnv(t, &fakeState{marked: map[string]bool{"s1": true}}, dropMux())
	ctx := inSession("s1")
	start := env.baseURL + "/a"
	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	hop := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))

	_, err := env.call(ctx, "GET", start, "")

	require.Error(t, err, "the connection dropped")
	assert.Equal(t, 1, countHits(env.log, "GET /b"), "one approval sends the hop once: the transport does not retry it")
}
