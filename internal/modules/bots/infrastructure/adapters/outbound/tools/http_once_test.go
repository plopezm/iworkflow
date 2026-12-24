package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// withArg returns a copy of the arguments with one top-level field replaced.
func withArg(args map[string]any, key string, value any) map[string]any {
	out := make(map[string]any, len(args)+1)
	for k, v := range args {
		out[k] = v
	}
	out[key] = value
	return out
}

// withHeader returns a copy of the arguments with one header set.
func withHeader(args map[string]any, name string, value string) map[string]any {
	headers := map[string]any{}
	for k, v := range args["headers"].(map[string]any) {
		headers[k] = v
	}
	headers[name] = value
	return withArg(args, "headers", headers)
}

// callWith runs http_request with the arguments, in the given context.
func (e writeEnv) callWith(ctx context.Context, args map[string]any) (string, error) {
	raw, _ := json.Marshal(args)
	return e.tool.Execute(ctx, raw)
}

// TestAllowOnceCoversOnlyTheSameBodyAcceptAndContentType: a one-time answer for a POST covers that body and those headers
// only. The user allowed "one"; another body, another Content-Type or another Accept asks again and sends nothing, and the
// allowed request still goes out afterwards.
func TestAllowOnceCoversOnlyTheSameBodyAcceptAndContentType(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	ctx := inSession("s1")
	allowed := map[string]any{
		"method": "POST", "url": env.baseURL + "/items", "body": "one",
		"headers": map[string]any{"Content-Type": "application/json", "Accept": "application/json"},
	}

	id := pendingOf(t, mustErr(env.callWith(ctx, allowed)))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	_, err := env.callWith(ctx, withArg(allowed, "body", "two"))
	pendingOf(t, err)
	_, err = env.callWith(ctx, withHeader(allowed, "Content-Type", "text/plain"))
	pendingOf(t, err)
	_, err = env.callWith(ctx, withHeader(allowed, "Accept", "text/html"))
	pendingOf(t, err)
	assert.Empty(t, env.log.list(), "requests the user did not allow send nothing")

	_, err = env.callWith(ctx, allowed)
	require.NoError(t, err, "the allowed request goes out")
	assert.Equal(t, []string{"POST /items"}, env.log.list())
}

// TestAllowAlwaysCoversAnyBodyOfTheSameMethodAndURL: an always answer stays the method and the URL, whatever the body and
// the headers are.
func TestAllowAlwaysCoversAnyBodyOfTheSameMethodAndURL(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{"s1": true}})
	ctx := inSession("s1")
	first := map[string]any{
		"method": "POST", "url": env.baseURL + "/items", "body": "one",
		"headers": map[string]any{"Content-Type": "application/json"},
	}

	id := pendingOf(t, mustErr(env.callWith(ctx, first)))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowAlways, "user"))

	_, err := env.callWith(ctx, withArg(first, "body", "two"))
	require.NoError(t, err)
	_, err = env.callWith(ctx, withHeader(first, "Content-Type", "text/plain"))
	require.NoError(t, err)
	assert.Equal(t, []string{"POST /items", "POST /items"}, env.log.list())
}

// TestAllowOnceLetsTheRedirectedRequestFinish: the user allows a GET once. Its redirect lands on an address the conversation
// has not seen, which asks for its own permission, and nothing is sent to it before. Once that is allowed too, the same
// request finishes; the first allowance was not used up by the attempt that stopped at the redirect.
func TestAllowOnceLetsTheRedirectedRequestFinish(t *testing.T) {
	state := &fakeState{marked: map[string]bool{"s1": true}}
	env := newWriteEnv(t, state)
	ctx := inSession("s1")
	start := env.baseURL + "/r"

	id := pendingOf(t, mustErr(env.call(ctx, "GET", start, "")))
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	_, err := env.call(ctx, "GET", start, "")
	hop := pendingOf(t, err)
	require.NoError(t, env.guard.Resolve(ctx, hop, guard.DecisionAllowOnce, "user"))

	out, err := env.call(ctx, "GET", start, "")
	require.NoError(t, err, "the request whose redirect was allowed finishes instead of asking for the first address again")
	assert.Contains(t, out, "HTTP 200")
	assert.Equal(t, "GET /other", env.log.list()[len(env.log.list())-1], "the redirect target was requested once it was allowed")
}
