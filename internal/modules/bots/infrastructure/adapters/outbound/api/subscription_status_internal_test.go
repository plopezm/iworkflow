package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/clilogin"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// An answer of `claude auth status` that does not say loggedIn (missing or null) is not "signed out": nothing in it says the
// login is missing, so it is unreadable and no sign-in starts on its word.
func TestParseClaudeStatusRefusesAnAnswerWithoutLoggedIn(t *testing.T) {
	for _, answer := range []string{`{}`, `{"loggedIn":null}`, `{"authMethod":"none"}`, `{"loggedIn":"no"}`, `not json`, ``} {
		_, ok := parseClaudeStatus([]byte(answer))
		assert.False(t, ok, "answer %q must be unreadable", answer)
	}
}

// The answers that do say it are read as they say.
func TestParseClaudeStatusReadsLoggedInEitherWay(t *testing.T) {
	loggedIn, ok := parseClaudeStatus([]byte(`{"loggedIn": true, "authMethod": "claude.ai"}`))
	assert.True(t, ok)
	assert.True(t, loggedIn)

	loggedIn, ok = parseClaudeStatus([]byte(`{"loggedIn": false, "authMethod": "none"}` + "\n"))
	assert.True(t, ok)
	assert.False(t, loggedIn)
}

// Through the probe: a status command that prints an answer without loggedIn is ErrSessionUnreadable, which starts nothing.
func TestProbeOfAnAnswerWithoutLoggedInIsUnreadable(t *testing.T) {
	script := filepath.Join(t.TempDir(), "claude")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nprintf '{}\\n'\n"), 0o700))
	logins := &SubscriptionLogins{
		runner:   clilogin.NewRunner(),
		lookPath: func(string) (string, error) { return script, nil },
	}

	loggedIn, err := logins.Probe(context.Background(), models.KindClaudeCode)

	assert.False(t, loggedIn)
	require.ErrorIs(t, err, berrors.ErrSessionUnreadable, "a missing loggedIn is not a missing login")
}
