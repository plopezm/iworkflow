package guard_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// The detail of a request is the full text of what it will run. The store keeps it with the pending request, so the user reads
// the whole call; a detail above the limit is refused, never cut, so no request is ever kept with a partial detail.

// The detail is kept with its pending request, byte for byte.
func TestRequestDetailIsKeptWithItsPendingRequest(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	detail := "{\n  \"title\": \"Fix login\"\n}"
	req := guard.Request{
		Actor: "bot1", Action: guard.ActionTool, Target: mustTarget(t, toolScope, `{"title":"Fix login"}`),
		Summary: "Create issue: Fix login", Detail: detail,
	}

	id := pendingIDOf(t, f.g.Authorize(ctx, req))

	pending, err := f.store.Lookup(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, detail, pending.Request.Detail)
}

// A detail above the limit is refused and stores nothing; a detail of exactly the limit is accepted.
func TestRequestRefusesADetailOverTheLimitInsteadOfCuttingIt(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	target := mustTarget(t, toolScope, `{}`)
	req := guard.Request{Actor: "bot1", Action: guard.ActionTool, Target: target, Summary: "s", Detail: strings.Repeat("d", guard.MaxDetailBytes+1)}

	assert.ErrorIs(t, f.g.Authorize(ctx, req), guard.ErrInvalidRequest)
	_, found, err := f.store.Pending(ctx, "bot1", guard.ActionTool, target)
	require.NoError(t, err)
	assert.False(t, found, "a refused detail stores no request")

	req.Detail = strings.Repeat("d", guard.MaxDetailBytes)
	pendingIDOf(t, f.g.Authorize(ctx, req))
}

// A detail with a NUL byte is refused, as a summary is.
func TestRequestRefusesADetailWithANULByte(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	req := guard.Request{Actor: "bot1", Action: guard.ActionTool, Target: mustTarget(t, toolScope, `{}`), Summary: "s", Detail: "a\x00b"}

	assert.ErrorIs(t, f.g.Authorize(ctx, req), guard.ErrInvalidRequest)
}

// PRESERVE: the detail is not part of the match. A one-time answer covers its exact target, whatever the detail says.
func TestDetailDoesNotChangeWhatAnAnswerCovers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	first := guard.Request{
		Actor: "bot1", Action: guard.ActionTool, Target: mustTarget(t, toolScope, `{"title":"a"}`),
		Summary: "s", Detail: "{\"title\": \"a\"}",
	}
	id := pendingIDOf(t, f.g.Authorize(ctx, first))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))

	other := first
	other.Detail = "a different rendering of the same target"
	require.NoError(t, f.g.Authorize(ctx, other), "the same target is covered whatever its detail says")
}
