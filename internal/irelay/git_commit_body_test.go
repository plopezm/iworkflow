package irelay

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// failingBody delivers the first bytes of a request and then fails, the way a dropped connection does.
type failingBody struct {
	sent bool
}

func (b *failingBody) Read(p []byte) (int, error) {
	if b.sent {
		return 0, errors.New("connection reset by peer")
	}
	b.sent = true
	return copy(p, `{"path":"ws/fix","message":"pi: wip"`), nil
}

func (b *failingBody) Close() error { return nil }

// commitRouteAnswer posts body to the commit route of a node with no worktree and returns the answer. A body the route
// refuses before it reads a worktree needs none, so the refusal is the only thing under test.
func commitRouteAnswer(t *testing.T, body io.Reader) (int, relayproto.ErrorResponse) {
	t.Helper()
	roots, err := NewRoots([]string{t.TempDir()})
	require.NoError(t, err)
	h := NewGitHandler(roots, DefaultLimits(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodPost, relayproto.GitWorktreeCommitPath, body)
	rec := httptest.NewRecorder()
	h.commitWorktreeRoute(rec, req)
	var answer relayproto.ErrorResponse
	if rec.Code != http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer), "a refusal is an error response: %s", rec.Body.String())
	}
	return rec.Code, answer
}

// A commit body over the request cap is refused as too large, with the protocol's invalid_request code and a message that
// names the cap. The refusal is not the generic malformed-JSON answer the truncated body used to get.
func TestCommitRouteRefusesAnOversizedBodyAsTooLarge(t *testing.T) {
	t.Parallel()
	body := `{"path":"ws/fix","message":"` + strings.Repeat("m", int(maxRequestLen)) + `"}`
	require.Greater(t, int64(len(body)), maxRequestLen)

	status, answer := commitRouteAnswer(t, strings.NewReader(body))

	assert.Equal(t, http.StatusRequestEntityTooLarge, status)
	assert.Equal(t, relayproto.CodeInvalidRequest, answer.Code)
	assert.Contains(t, answer.Message, "larger than the node accepts")
	assert.NotContains(t, answer.Message, "malformed", "an oversized body is not reported as malformed JSON")
}

// A body that fails while it is read is refused as unreadable, not decoded from the bytes that arrived before the failure.
func TestCommitRouteRefusesABodyThatFailsWhileItIsRead(t *testing.T) {
	t.Parallel()

	status, answer := commitRouteAnswer(t, &failingBody{})

	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, relayproto.CodeInvalidRequest, answer.Code)
	assert.Contains(t, answer.Message, "could not be read")
	assert.NotContains(t, answer.Message, "malformed", "a failed read is not reported as malformed JSON")
}

// A body exactly at the cap is not refused as too large: the cap is inclusive, and only the bytes past it are refused.
func TestCommitRouteAcceptsABodyExactlyAtTheCap(t *testing.T) {
	t.Parallel()
	head := `{"path":"ws/fix","message":"`
	tail := `"}`
	padding := int(maxRequestLen) - len(head) - len(tail)
	body := head + strings.Repeat("m", padding) + tail
	require.EqualValues(t, maxRequestLen, len(body))

	status, answer := commitRouteAnswer(t, strings.NewReader(body))

	assert.NotEqual(t, http.StatusRequestEntityTooLarge, status, "a body at the cap is read, not refused as too large: %s", answer.Message)
}
