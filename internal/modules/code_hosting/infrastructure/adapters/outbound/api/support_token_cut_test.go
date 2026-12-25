package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The token is removed from the provider's text before the text is cut, so a cut never leaves a prefix of it behind.
func TestErrorMessageRemovesTheTokenBeforeItCutsTheBody(t *testing.T) {
	const token = "glpat-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	body := strings.Repeat("x", maxErrorBodyRunes-20) + token + " trailing"

	msg := errorMessage(body, http.StatusBadRequest, token)

	assert.NotContains(t, msg, token[:10], "no prefix of the token survives the cut")
	assert.NotContains(t, msg, "glpat-")
}

// The provider text without a token is cut as before.
func TestErrorMessageStillCutsALongBody(t *testing.T) {
	msg := errorMessage(strings.Repeat("y", maxErrorBodyRunes+50), http.StatusBadRequest)
	assert.Len(t, msg, maxErrorBodyRunes)
}
