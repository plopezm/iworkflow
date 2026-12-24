package guard_test

import (
	"context"
	"testing"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	writeOther   string = "POST https://api.example.com/items/2"
	writeMethod  string = "PUT https://api.example.com/items"
	writeNetURL  string = "https://api.example.com/items"
	writeReadKey string = "/data/bot1/notes.txt"
)

// writeRequest is the request of a data-changing HTTP call by bot1.
// writeTarget is a data-changing request as the tools name it: the method and URL, then the body and headers it sends.
var writeTarget string = guard.HTTPRequestTarget("POST", "https://api.example.com/items", "", "", nil)

func writeRequest(target string) guard.Request {
	return guard.Request{Actor: "bot1", Action: guard.ActionHTTPRequest, Target: target}
}

// TestHTTPWriteGrantCoversOnlyItsExactMethodAndURL: an always grant for one method and URL opens neither another URL
// nor another method, not even a URL that only extends it.
func TestHTTPWriteGrantCoversOnlyItsExactMethodAndURL(t *testing.T) {
	assert.True(t, guard.Covers(guard.ActionHTTPRequest, writeTarget, writeTarget))
	assert.False(t, guard.Covers(guard.ActionHTTPRequest, writeTarget, writeOther))
	assert.False(t, guard.Covers(guard.ActionHTTPRequest, writeTarget, writeMethod))
	assert.False(t, guard.Covers(guard.ActionHTTPRequest, writeTarget, writeNetURL))
}

// TestHTTPWriteRequestIsAskedAndAlwaysGrantStaysExact: the first request asks; an always answer allows that exact
// method and URL, and no other.
func TestHTTPWriteRequestIsAskedAndAlwaysGrantStaysExact(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	err := f.g.Authorize(ctx, writeRequest(writeTarget))
	id := pendingIDOf(t, err)
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowAlways, "user"))

	require.NoError(t, f.g.Authorize(ctx, writeRequest(writeTarget)))
	require.NoError(t, f.g.Authorize(ctx, writeRequest(writeTarget)))
	assert.ErrorIs(t, f.g.Authorize(ctx, writeRequest(writeOther)), guard.ErrPermissionRequired)
	assert.ErrorIs(t, f.g.Authorize(ctx, writeRequest(writeMethod)), guard.ErrPermissionRequired)
}

// TestHTTPWriteOnceGrantIsSpent: an allow once answer covers one call only.
func TestHTTPWriteOnceGrantIsSpent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	id := pendingIDOf(t, f.g.Authorize(ctx, writeRequest(writeTarget)))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	require.NoError(t, f.g.Authorize(ctx, writeRequest(writeTarget)))
	assert.ErrorIs(t, f.g.Authorize(ctx, writeRequest(writeTarget)), guard.ErrPermissionRequired)
}

// TestHTTPWriteIsNotAuthorizedByAnotherKindOfGrant: a net, exec or file grant that names the same text never covers an
// HTTP write.
func TestHTTPWriteIsNotAuthorizedByAnotherKindOfGrant(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, grant := range []guard.Grant{
		{ID: "g-net", Actor: "bot1", Action: guard.ActionNet, Target: writeNetURL, DecidedBy: "user"},
		{ID: "g-exec", Actor: "bot1", Action: guard.ActionExec, Target: writeTarget, DecidedBy: "user"},
		{ID: "g-read", Actor: "bot1", Action: guard.ActionRead, Target: writeReadKey, DecidedBy: "user"},
	} {
		require.NoError(t, f.store.Save(ctx, grant))
	}
	assert.ErrorIs(t, f.g.Authorize(ctx, writeRequest(writeTarget)), guard.ErrPermissionRequired)
}

// TestHTTPWriteDenyIsRemembered: a refusal stays in force for the same request and sends nothing.
func TestHTTPWriteDenyIsRemembered(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	id := pendingIDOf(t, f.g.Authorize(ctx, writeRequest(writeTarget)))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionDeny, "user"))

	assert.ErrorIs(t, f.g.Authorize(ctx, writeRequest(writeTarget)), guard.ErrDenied)
	assert.Equal(t, guard.OutcomeDenied, lastOutcome(t, f.audit))
}

// TestHTTPWriteRejectsAnEmptyTarget: the target is required, as for every action.
func TestHTTPWriteRejectsAnEmptyTarget(t *testing.T) {
	f := newFixture(t)
	err := f.g.Authorize(context.Background(), writeRequest(""))
	assert.ErrorIs(t, err, guard.ErrInvalidRequest)
}
