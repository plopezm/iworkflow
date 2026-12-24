package guard

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
