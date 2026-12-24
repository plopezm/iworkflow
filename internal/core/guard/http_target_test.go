package guard

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOneTimeHTTPTargetCoversOnlyItsOwnDetail: a one-time answer names the body, Accept and Content-Type of its request, so it
// covers that request and no other with the same method and URL.
func TestOneTimeHTTPTargetCoversOnlyItsOwnDetail(t *testing.T) {
	body := "one"
	granted := HTTPRequestTarget("POST", "https://api.example.com/items", "application/json", "application/json", &body)
	same := HTTPRequestTarget("POST", "https://api.example.com/items", "application/json", "application/json", &body)
	other := "two"
	otherBody := HTTPRequestTarget("POST", "https://api.example.com/items", "application/json", "application/json", &other)
	otherAccept := HTTPRequestTarget("POST", "https://api.example.com/items", "text/html", "application/json", &body)

	assert.True(t, Covers(ActionHTTPRequest, granted, same))
	assert.False(t, Covers(ActionHTTPRequest, granted, otherBody), "another body is not covered")
	assert.False(t, Covers(ActionHTTPRequest, granted, otherAccept), "another Accept is not covered")
}

// TestAlwaysHTTPTargetCoversTheMethodAndURLOnly: an always answer stores the method and the URL, so it covers every body and
// header of them, and never another method or URL.
func TestAlwaysHTTPTargetCoversTheMethodAndURLOnly(t *testing.T) {
	body := "one"
	request := HTTPRequestTarget("POST", "https://api.example.com/items", "", "", &body)
	stored := GrantTargetFor(ActionHTTPRequest, DecisionAllowAlways, request)
	assert.Equal(t, "POST https://api.example.com/items", stored)

	other := "two"
	assert.True(t, Covers(ActionHTTPRequest, stored, HTTPRequestTarget("POST", "https://api.example.com/items", "text/plain", "text/plain", &other)))
	assert.False(t, Covers(ActionHTTPRequest, stored, HTTPRequestTarget("PUT", "https://api.example.com/items", "", "", &other)), "another method is not covered")
	assert.False(t, Covers(ActionHTTPRequest, stored, HTTPRequestTarget("POST", "https://api.example.com/items2", "", "", &other)), "another URL is not covered")
}

// TestOneTimeGrantTargetKeepsTheDetail: a one-time answer stores the whole target, body and headers included.
func TestOneTimeGrantTargetKeepsTheDetail(t *testing.T) {
	body := "one"
	request := HTTPRequestTarget("GET", "https://example.com/a", "", "", nil)
	assert.Equal(t, request, GrantTargetFor(ActionHTTPRequest, DecisionAllowOnce, request))
	assert.NotEqual(t, HTTPRequestBase(request), request)
	_ = body
}

// fixedClock and countingIDs are what the legacy-grant test needs of a store.
type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }

type countingIDs struct{ n int }

func (c *countingIDs) NewID() string {
	c.n++
	return fmt.Sprintf("id-%d", c.n)
}

// TestLegacyOnceGrantCoversNoHTTPRequest: a one-time grant stored before the target named the body and headers held only the
// method and the URL, and it would cover every request of them. It covers nothing now: a request needs a new answer.
func TestLegacyOnceGrantCoversNoHTTPRequest(t *testing.T) {
	ctx := context.Background()
	store, err := NewMemoryStore(fixedClock{}, &countingIDs{})
	require.NoError(t, err)
	require.NoError(t, store.Save(ctx, Grant{
		ID: "legacy", Actor: "b1", Action: ActionHTTPRequest, Target: "POST https://api.example.com/items",
		Once: true, DecidedBy: "user", CreatedAt: fixedClock{}.Now(),
	}))
	g, err := NewGuard(Config{
		Roots: func(context.Context, string) (string, error) { return t.TempDir(), nil },
		Store: store, Auditor: NewMemoryAuditor(), Clock: fixedClock{},
	})
	require.NoError(t, err)
	body := "{}"
	for _, target := range []string{
		HTTPRequestTarget("POST", "https://api.example.com/items", "", "", &body),
		HTTPRequestTarget("POST", "https://api.example.com/items", "application/json", "application/json", &body),
	} {
		err := g.Authorize(ctx, Request{Actor: "b1", Action: ActionHTTPRequest, Target: target})
		var required *PermissionRequiredError
		assert.True(t, errors.As(err, &required), "a legacy one-time grant does not cover %q: %v", target, err)
	}
}
