package bots_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// TestPendingHTTPRequestShowsWhatAOneTimeAnswerCovers: the permission screen shows the detail a one-time answer covers,
// the Accept and Content-Type values and the body by its length and digest, and never the body itself.
func TestPendingHTTPRequestShowsWhatAOneTimeAnswerCovers(t *testing.T) {
	env := screenSetup(t)
	const secretBody = `{"token":"s3cr3t-value-that-must-not-show"}`
	target := guard.HTTPRequestTarget("POST", "https://api.example.com/items", "application/json", "application/json", ptr(secretBody))
	err := env.guard.Authorize(context.Background(), guard.Request{Actor: "helper", Action: guard.ActionHTTPRequest, Target: target})
	var required *guard.PermissionRequiredError
	require.True(t, errors.As(err, &required), "the request waits for the user: %v", err)

	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	page := rec.Body.String()

	sum := sha256.Sum256([]byte(secretBody))
	digest := hex.EncodeToString(sum[:])
	scope := sectionOf(page, `data-permission-once-scope`)
	require.NotEmpty(t, scope, "the open request shows the scope of a one-time answer")
	assert.Contains(t, scope, "application/json", "the Accept and Content-Type values are shown")
	assert.Contains(t, scope, digest[:16], "the body is shown by its digest")
	assert.NotContains(t, page, "s3cr3t-value-that-must-not-show", "the body and its secrets are never shown")
	assert.True(t, strings.Contains(page, "https://api.example.com/items"), "the request is still named")
}

// ptr returns a pointer to s.
func ptr(s string) *string { return &s }

// sectionOf returns the part of the page that starts at marker, up to the next closing tag of a div or span: enough to
// check what one element shows.
func sectionOf(page string, marker string) string {
	start := strings.Index(page, marker)
	if start < 0 {
		return ""
	}
	end := strings.Index(page[start:], "</")
	if end < 0 {
		return page[start:]
	}
	return page[start : start+end]
}
