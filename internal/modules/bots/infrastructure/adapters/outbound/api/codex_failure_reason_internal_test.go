package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	codexFlagReason = "the CLI rejected a flag, which may mean its version does not match"
	codexRateReason = "rate limit reached, try again later"
)

// Only the CLI's own error line names a reason: the word followed by its colon ("ERROR:" or "error:"). A line that merely starts
// with the word, such as a repeated sentence of the conversation, names none.
func TestCodexFailureReasonNeedsTheErrorColon(t *testing.T) {
	assert.Empty(t, codexFailureReason("errors in the rate limit notes\n"))
	assert.Empty(t, codexFailureReason("error handling of the quota page\n"))
}

// An unknown model is reported with a bare "unrecognized" line: that is not a rejected flag.
func TestCodexFailureReasonDoesNotCallAnUnknownModelAFlag(t *testing.T) {
	assert.Empty(t, codexFailureReason("error: unrecognized model 'gpt-9'\n"))
}

// The CLI's own error lines keep their reasons.
func TestCodexFailureReasonKeepsTheReasonsOfTheCLIsErrorLines(t *testing.T) {
	assert.Equal(t, codexFlagReason, codexFailureReason("error: unexpected argument '--effort' found\n"))
	assert.Equal(t, codexFlagReason, codexFailureReason("error: unrecognized option '--x'\n"))
	assert.Equal(t, codexRateReason, codexFailureReason("ERROR: Rate limit reached for the model.\n"))
}
