package bots_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// A write whose arguments repeat a key is refused before anything is asked: the user would otherwise see both values while only one
// of them is sent. Nothing runs and nothing is stored.
func TestIntegrationWriteRefusesARepeatedKey(t *testing.T) {
	fake := newItgFake("fake")
	e := newItgEnv(t, fake)
	text := `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"first","title":"second"}}`

	_, err := e.raw(text)

	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.Empty(t, e.approvals.asked, "nothing is asked")
	assert.Empty(t, fake.runs, "nothing runs")
}

// An integration that is not configured reads as not configured, even when its credentials cannot be read: the state of the
// configuration is known, so the answer does not turn into "unavailable".
func TestIntegrationUnconfiguredReadsNotConfiguredEvenWhenSecretsFail(t *testing.T) {
	fake := newItgFake("fake")
	fake.configured = false
	fake.secretsErr = errors.New("keychain locked")
	e := newItgEnv(t, fake)

	_, err := e.call(itgRunArgs("fake", "list_issues", map[string]any{"repo": "o/r"}))

	assert.ErrorIs(t, err, berrors.ErrIntegrationNotConfigured)
	assert.NotErrorIs(t, err, berrors.ErrIntegrationUnavailable)
	assert.Empty(t, fake.runs)
}

// A configured integration whose credentials cannot be read is unavailable, and nothing runs.
func TestIntegrationConfiguredReadsUnavailableWhenSecretsFail(t *testing.T) {
	fake := newItgFake("fake")
	fake.secretsErr = errors.New("keychain locked")
	e := newItgEnv(t, fake)

	_, err := e.call(itgRunArgs("fake", "list_issues", map[string]any{"repo": "o/r"}))

	assert.ErrorIs(t, err, berrors.ErrIntegrationUnavailable)
	assert.Empty(t, fake.runs)
}

// Every invisible code point is shown as an escape in the summary and the detail, not only the categories the escape already
// covered: variation selectors, the Hangul fillers, the combining grapheme joiner and the braille blank.
func TestIntegrationShowsEveryInvisibleCodePointEscaped(t *testing.T) {
	invisible := []rune{'️', '\U000E0100', '᠋', 'ㅤ', 'ᅟ', 'ᅠ', 'ﾠ', '͏', '⠀'}
	fake := newItgFake("fake")
	e := newItgEnv(t, fake)
	title := "a"
	for _, r := range invisible {
		title += string(r) + "b"
	}

	_, err := e.call(itgRunArgs("fake", "create_issue", map[string]any{"repo": "owner/repo", "title": title}))

	itgPending(t, err)
	ask := e.approvals.asked[0]
	for _, r := range invisible {
		assert.NotContains(t, ask.Summary, string(r), "summary shows %U as itself", r)
		assert.NotContains(t, ask.Detail, string(r), "detail shows %U as itself", r)
	}
	assert.Contains(t, ask.Summary, `\ufe0f`, "the variation selector is an escape")
	assert.Contains(t, ask.Detail, `\u3164`, "the Hangul filler is an escape")
}

// A credential written in a write through unicode escapes is the credential once decoded, so the write is refused before anything is
// asked, and the detail never shows it.
func TestIntegrationRefusesACredentialWrittenWithEscapes(t *testing.T) {
	fake := newItgFake("fake")
	fake.secrets = []string{"tok-SECRET-123456789"}
	e := newItgEnv(t, fake)
	text := `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"tok-SECRET-123456789"}}`

	_, err := e.raw(text)

	require.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.False(t, strings.Contains(err.Error(), "SECRET"), "the error does not show the credential")
	assert.Empty(t, e.approvals.asked)
	assert.Empty(t, fake.runs)
}
