package guard_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// switchAuditor records through the audit of the fixture while fail is set to false, and fails every record while it is set.
type switchAuditor struct {
	fail  atomic.Bool
	audit *guard.MemoryAuditor
}

func (a *switchAuditor) Record(ctx context.Context, event guard.Event) error {
	if a.fail.Load() {
		return errors.New("audit sink unavailable")
	}
	return a.audit.Record(ctx, event)
}

// guardWith builds a guard on the fixture's roots and store with the given auditor.
func guardWith(t *testing.T, f fixture, auditor guard.Auditor) *guard.Guard {
	t.Helper()
	g, err := guard.NewGuard(guard.Config{
		Roots:   func(_ context.Context, _ string) (string, error) { return f.root, nil },
		Store:   f.store,
		Auditor: auditor,
		Clock:   fixedClock{},
	})
	require.NoError(t, err)
	return g
}

// An allow-once grant is not spent by a call whose audit record failed: the call does not run, and the grant is still there for
// the next call.
func TestAuditFailureDoesNotSpendAnAllowOnceGrant(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}
	id := pendingIDOf(t, f.g.Authorize(ctx, req))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "pablo"))

	failing := &switchAuditor{audit: f.audit}
	failing.fail.Store(true)
	err := guardWith(t, f, failing).Authorize(ctx, req)
	require.Error(t, err, "the call does not run when its record cannot be written")

	assert.NoError(t, f.g.Authorize(ctx, req), "the grant was not spent by the failed call")
	assert.ErrorIs(t, f.g.Authorize(ctx, req), guard.ErrPermissionRequired, "the one answer is spent by a call that ran")
}

// An allow-always grant on a directory does not override a deny the user gave the exact file earlier.
func TestAllowAlwaysDoesNotOverrideAnEarlierExactDeny(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	denied := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}
	id := pendingIDOf(t, f.g.Authorize(ctx, denied))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionDeny, "pablo"))

	dir := filepath.Dir(f.outside)
	dirID := pendingIDOf(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: dir}))
	require.NoError(t, f.g.Resolve(ctx, dirID, guard.DecisionAllowAlways, "pablo"))

	err := f.g.Authorize(ctx, denied)
	assert.ErrorIs(t, err, guard.ErrDenied, "the exact deny still holds under the always grant of its directory")
	assert.NoError(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: filepath.Join(dir, "other.txt")}),
		"the always grant still covers the rest of the directory")
}

// The agent-starting scopes never take an allow-always answer: resolving one is refused, and an always grant already stored for
// them covers nothing. The one-time answer for the exact call still works.
func TestAgentStartingScopesAcceptOnlyOneTimeAnswers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	const scope = "tasks:start:4f1c2b3a-0000-4000-8000-000000000001"
	req := guard.Request{Actor: "bot1", Action: guard.ActionTool, Target: mustTarget(t, scope, `{"task_id":"x"}`), Summary: "Start the task"}
	id := pendingIDOf(t, f.g.Authorize(ctx, req))

	assert.ErrorIs(t, f.g.Resolve(ctx, id, guard.DecisionAllowAlways, "pablo"), guard.ErrInvalidRequest)
	open, found, err := f.store.Pending(ctx, "bot1", guard.ActionTool, req.Target)
	require.NoError(t, err)
	require.True(t, found)
	assert.True(t, open.Open(), "a refused always answer leaves the request open")

	require.NoError(t, f.store.Save(ctx, guard.Grant{ID: "old-always", Actor: "bot1", Action: guard.ActionTool, Target: scope, DecidedBy: "pablo", CreatedAt: fixedNow}))
	err = f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionTool, Target: mustTarget(t, scope, `{"task_id":"y"}`), Summary: "Start the task"})
	assert.ErrorIs(t, err, guard.ErrPermissionRequired, "a stored always grant for an agent-starting scope is ignored")

	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "pablo"))
	assert.NoError(t, f.g.Authorize(ctx, req), "the one-time answer covers its exact call")
}

// A stored always grant still covers its integration scope: only agent-starting scopes are once only.
func TestIntegrationAlwaysGrantsStillCoverTheirScope(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	require.NoError(t, f.store.Save(ctx, guard.Grant{ID: "always", Actor: "bot1", Action: guard.ActionTool, Target: toolScope, DecidedBy: "pablo", CreatedAt: fixedNow}))
	assert.NoError(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionTool, Target: mustTarget(t, toolScope, `{"title":"x"}`), Summary: "s"}))
}

// OnceOnlyRequest is true for the tool requests of the agent-starting scopes, whatever their arguments, and false for the rest.
func TestOnceOnlyRequestNamesTheAgentStartingScopes(t *testing.T) {
	for _, scope := range []string{"tasks:launch:4f1c2b3a-0000-4000-8000-000000000001", "tasks:start:4f1c2b3a-0000-4000-8000-000000000001", "tasks:send:4f1c2b3a-0000-4000-8000-000000000001"} {
		assert.True(t, guard.OnceOnlyRequest(guard.ActionTool, mustTarget(t, scope, `{}`)), scope)
	}
	assert.False(t, guard.OnceOnlyRequest(guard.ActionTool, mustTarget(t, toolScope, `{}`)), "an integration write may be allowed always")
	assert.False(t, guard.OnceOnlyRequest(guard.ActionWrite, "/data/bot1/a.txt"))
	assert.False(t, guard.OnceOnlyRequest(guard.ActionTool, "tasks:start4f1c"), "a target that is not a tool request")
}
