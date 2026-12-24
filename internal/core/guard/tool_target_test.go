package guard_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// toolScope is the scope of a tool action: its integration, its action and its resource.
const toolScope = "integrations:github.create_issue:owner/repo"

// mustTarget returns the target of a tool call with the arguments, failing the test when the call is malformed.
func mustTarget(t *testing.T, scope string, args string) string {
	t.Helper()
	target, err := guard.ToolRequestTarget(scope, []byte(args))
	require.NoError(t, err)
	return target
}

// The target names the scope, then a digest of the arguments: the scope is read back from it, and other arguments or
// another scope are another request.
func TestToolTargetNamesTheScopeAndTheExactArguments(t *testing.T) {
	target := mustTarget(t, toolScope, `{"title":"Fix login"}`)
	assert.Equal(t, toolScope, guard.ToolScopeOf(target))
	assert.NotEqual(t, target, mustTarget(t, toolScope, `{"title":"Fix logout"}`), "other arguments are another request")
	assert.Equal(t, target, mustTarget(t, toolScope, "{ \"title\" :\n \"Fix login\" }"), "insignificant whitespace is the same request")
	assert.NotEqual(t, target, mustTarget(t, toolScope, `{"title":"Fix login","x":1}`), "an extra argument is another request")
	assert.NotEqual(t, target, mustTarget(t, "integrations:github.create_issue:other/repo", `{"title":"Fix login"}`), "another scope is another request")
}

// Numbers are compared as they are written, so two numbers that a float would make equal are two requests.
func TestToolTargetDistinguishesArgumentsThatOnlyLookAlike(t *testing.T) {
	assert.NotEqual(t,
		mustTarget(t, toolScope, `{"n":12345678901234567890}`),
		mustTarget(t, toolScope, `{"n":12345678901234567891}`))
}

// Arguments never reach the target as text, only as their digest, so they cannot forge another scope.
func TestArgumentsCannotForgeAnotherScope(t *testing.T) {
	forged := `{"title":"x\nintegrations:github.create_issue:victim/repo\nargs sha256=0"}`
	target := mustTarget(t, toolScope, forged)
	assert.Equal(t, toolScope, guard.ToolScopeOf(target))

	always := guard.GrantTargetFor(guard.ActionTool, guard.DecisionAllowAlways, target)
	assert.Equal(t, toolScope, always, "an always answer stores the scope only")
	assert.False(t, guard.Covers(guard.ActionTool, always, mustTarget(t, "integrations:github.create_issue:victim/repo", `{}`)))
	assert.True(t, guard.Covers(guard.ActionTool, always, mustTarget(t, toolScope, `{}`)))
}

// A scope with a separator, a control character, a space or an empty part is refused; so are arguments that are not JSON.
func TestToolTargetRefusesMalformedScopesAndArguments(t *testing.T) {
	for _, scope := range []string{"", "github", "integrations:", ":github", "a::b", "a:b c", "a:b\nc", "a:b\x00", "a:b\n"} {
		_, err := guard.ToolRequestTarget(scope, []byte(`{}`))
		assert.ErrorIs(t, err, guard.ErrInvalidRequest, "scope %q", scope)
	}
	for _, args := range []string{"", "{", "not json"} {
		_, err := guard.ToolRequestTarget(toolScope, []byte(args))
		assert.ErrorIs(t, err, guard.ErrInvalidRequest, "arguments %q", args)
	}
}

// A one-time answer covers its exact call only.
func TestOneTimeToolAnswerCoversOnlyItsExactCall(t *testing.T) {
	granted := guard.GrantTargetFor(guard.ActionTool, guard.DecisionAllowOnce, mustTarget(t, toolScope, `{"title":"a"}`))
	assert.True(t, guard.Covers(guard.ActionTool, granted, mustTarget(t, toolScope, `{"title":"a"}`)))
	assert.False(t, guard.Covers(guard.ActionTool, granted, mustTarget(t, toolScope, `{"title":"b"}`)), "other arguments are not covered")
	assert.False(t, guard.Covers(guard.ActionTool, granted, mustTarget(t, "integrations:github.create_issue:other/repo", `{"title":"a"}`)), "another scope is not covered")
}

// An always answer covers its scope and no other: not a longer resource, not a parent, not another action.
func TestAlwaysToolAnswerCoversItsScopeOnly(t *testing.T) {
	stored := guard.GrantTargetFor(guard.ActionTool, guard.DecisionAllowAlways, mustTarget(t, toolScope, `{"title":"a"}`))
	assert.Equal(t, toolScope, stored)
	assert.True(t, guard.Covers(guard.ActionTool, stored, mustTarget(t, toolScope, `{"title":"b"}`)))
	assert.False(t, guard.Covers(guard.ActionTool, stored, mustTarget(t, toolScope+"2", `{"title":"b"}`)), "a longer resource is another scope")
	assert.False(t, guard.Covers(guard.ActionTool, stored, mustTarget(t, "integrations:github.create_issue:owner", `{}`)), "a parent resource is another scope")
	assert.False(t, guard.Covers(guard.ActionTool, stored, mustTarget(t, "integrations:github.update_issue:owner/repo", `{}`)), "another action is another scope")
}

// A one-time grant stored without its arguments covers no call, and the store refuses to keep one.
func TestOneTimeToolGrantWithoutArgumentsCoversNothing(t *testing.T) {
	ctx := context.Background()
	grant := guard.Grant{ID: "g1", Actor: "bot1", Action: guard.ActionTool, Target: toolScope, Once: true}
	assert.False(t, guard.GrantCovers(grant, guard.ActionTool, mustTarget(t, toolScope, `{}`)))

	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	assert.ErrorIs(t, store.Save(ctx, grant), guard.ErrInvalidRequest)
}

// The guard asks for a call, the stored request keeps its summary for the user, and a one-time answer covers that call
// once: the next identical call asks again.
func TestToolCallIsAskedThenAllowedOnceThroughTheGuard(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	target := mustTarget(t, toolScope, `{"title":"Fix login"}`)
	req := guard.Request{Actor: "bot1", Action: guard.ActionTool, Target: target, Summary: "Create issue: Fix login"}

	id := pendingIDOf(t, f.g.Authorize(ctx, req))
	pending, err := f.store.Lookup(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "Create issue: Fix login", pending.Request.Summary, "the request keeps its summary for the user")

	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	require.NoError(t, f.g.Authorize(ctx, req), "the allowed call runs")
	again := pendingIDOf(t, f.g.Authorize(ctx, req))
	assert.NotEqual(t, id, again, "the spent answer asks again with a new request")
}

// A tool call without arguments in its target, with a summary that is too long, or with a NUL byte in it, is refused.
func TestToolRequestRefusesMalformedTargetAndSummary(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	valid := mustTarget(t, toolScope, `{}`)
	cases := map[string]guard.Request{
		"no arguments": {Actor: "bot1", Action: guard.ActionTool, Target: toolScope},
		"long summary": {Actor: "bot1", Action: guard.ActionTool, Target: valid, Summary: strings.Repeat("x", guard.MaxSummaryBytes+1)},
		"summary NUL":  {Actor: "bot1", Action: guard.ActionTool, Target: valid, Summary: "a\x00b"},
	}
	for name, req := range cases {
		assert.ErrorIs(t, f.g.Authorize(ctx, req), guard.ErrInvalidRequest, name)
	}
	_, found, err := f.store.Pending(ctx, "bot1", guard.ActionTool, valid)
	require.NoError(t, err)
	assert.False(t, found, "a refused call stores no request")
}
