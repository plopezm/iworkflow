package tools

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHeaderNamesThatDifferOnlyInCaseAreRefused: "Accept" and "accept" name one header. Sent both, the one the checks read and
// the one the server gets could differ, so a request that repeats a name in another case is refused, and nothing is sent.
func TestHeaderNamesThatDifferOnlyInCaseAreRefused(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{}})
	args := map[string]any{
		"method": "GET", "url": env.baseURL + "/items",
		"headers": map[string]any{"Accept": "text/html", "accept": "application/json"},
	}

	_, err := env.callWith(inSession("s1"), args)

	require.Error(t, err, "a repeated header name is refused")
	assert.Contains(t, err.Error(), "more than once")
	assert.Empty(t, env.log.list(), "nothing is sent")
}

// The same for the content type, with a request that has a body.
func TestContentTypeRepeatedInAnotherCaseIsRefused(t *testing.T) {
	env := newWriteEnv(t, &fakeState{marked: map[string]bool{}})
	args := map[string]any{
		"method": "POST", "url": env.baseURL + "/items", "body": "{}",
		"headers": map[string]any{"Content-Type": "application/json", "content-type": "text/plain"},
	}

	_, err := env.callWith(inSession("s1"), args)

	require.Error(t, err)
	assert.Empty(t, env.log.list())
}
