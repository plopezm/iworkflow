package bots_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// itgWideActions are three read actions with large schemas, so the list of their integration is longer than a result may be.
func itgWideActions() []models.IntegrationAction {
	schema := `{"type":"object","properties":{"p":{"type":"string","description":"` + strings.Repeat("d", 7000) + `"}}}`
	return []models.IntegrationAction{
		itgMust(models.NewIntegrationAction("one", "The first wide action.", models.AccessRead, json.RawMessage(schema))),
		itgMust(models.NewIntegrationAction("two", "The second wide action.", models.AccessRead, json.RawMessage(schema))),
		itgMust(models.NewIntegrationAction("three", "The third wide action.", models.AccessRead, json.RawMessage(schema))),
	}
}

// assertNoHiddenRunes fails for each control, format, separator or space character other than a plain space or a line break.
func assertNoHiddenRunes(t *testing.T, text string) {
	t.Helper()
	for _, r := range text {
		if r == '\n' || r == ' ' {
			continue
		}
		hidden := unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || unicode.Is(unicode.Zs, r)
		assert.False(t, hidden, "hidden character %U", r)
	}
}

// The approval shows the complete arguments the write will run with, not only the summary: a long title and a long body are
// whole in the detail, with each argument on its own line.
func TestIntegrationWriteKeepsTheCompleteArgumentsForTheUser(t *testing.T) {
	fake := newItgFake("fake")
	e := newItgEnv(t, fake)
	title := strings.Repeat("t", 600)
	body := strings.Repeat("b", 3000) + " END"

	_, err := e.call(itgRunArgs("fake", "create_issue", map[string]any{"repo": "owner/repo", "title": title, "body": body}))

	itgPending(t, err)
	detail := e.approvals.asked[0].Detail
	assert.Contains(t, detail, title, "the whole title is shown")
	assert.Contains(t, detail, body, "the whole body is shown")
	assert.Contains(t, detail, `"repo": "owner/repo"`, "each argument is on its own line")
	assert.LessOrEqual(t, len(detail), guard.MaxDetailBytes)
}

// Every cut says what it left out: the headline, a long field.
func TestIntegrationSummaryNamesEachCut(t *testing.T) {
	fake := newItgFake("fake")
	fake.headline = strings.Repeat("h", 300)
	e := newItgEnv(t, fake)

	_, err := e.call(itgRunArgs("fake", "create_issue", map[string]any{"repo": "owner/repo", "title": strings.Repeat("t", 500)}))

	itgPending(t, err)
	summary := e.approvals.asked[0].Summary
	assert.Contains(t, summary, "[cut: 100 characters left out]", "the headline is cut to 200 characters, and the cut says so")
	assert.Contains(t, summary, "[cut: 380 characters left out]", "the title is cut to 120 characters, and the cut says so")
	assert.LessOrEqual(t, len(summary), guard.MaxSummaryBytes)
}

// Invisible and bidirectional characters are shown as escapes, in the summary and in the arguments, never dropped silently.
func TestIntegrationShowsInvisibleCharactersEscapedInTheSummaryAndTheArguments(t *testing.T) {
	fake := newItgFake("fake")
	e := newItgEnv(t, fake)
	title := "Fix\u202e lin\u2066k\u2069\u200b login"

	_, err := e.call(itgRunArgs("fake", "create_issue", map[string]any{"repo": "owner/repo", "title": title}))

	itgPending(t, err)
	asked := e.approvals.asked[0]
	assert.Contains(t, asked.Summary, `title: Fix\u202e lin\u2066k\u2069\u200b login`, "the summary shows each character as an escape")
	assert.Contains(t, asked.Detail, `"title": "Fix\u202e lin\u2066k\u2069\u200b login"`, "the arguments show each character as an escape")
	assertNoHiddenRunes(t, asked.Summary)
	assertNoHiddenRunes(t, asked.Detail)
}

// A write whose arguments carry a credential of the integration is refused before anything is asked, in every JSON spelling of
// the text: plain, or with a \u escape for one of its characters. The write does not run and no request is stored.
func TestIntegrationRefusesAWriteThatCarriesADeclaredCredential(t *testing.T) {
	const token = "ghp_0123456789abcdefABCDEF0123"
	cases := map[string]string{
		"plain":        `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"t","body":"use ` + token + `"}}`,
		"json escaped": `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"t","body":"use \u0067hp_0123456789abcdefABCDEF0123"}}`,
		"repeated key": `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"t","body":"use ` + token + `","body":"x"}}`,
		"in a key":     `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"t","` + token + `":"x"}}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			fake := newItgFake("fake")
			fake.secrets = []string{token}
			e := newItgEnv(t, fake)

			_, err := e.raw(raw)

			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
			assert.NotErrorIs(t, err, berrors.ErrApprovalPending)
			assert.NotContains(t, err.Error(), "ghp_0123")
			assert.Empty(t, e.approvals.asked, "nothing is asked")
			assert.Empty(t, fake.runs, "nothing runs")
		})
	}
}

// The approval shows the text exactly as the write will send it: text that looks like a credential but is not a declared secret is
// shown as it is. Only the characters a reader cannot see become escapes.
func TestIntegrationApprovalShowsTheTextExactlyAsItWillBeSent(t *testing.T) {
	const bearer = "Authorization: Bearer abc.def-ghi12345"
	const token = "ghp_0123456789abcdefABCDEF0123"
	e := newItgEnv(t, newItgFake("fake"))

	_, err := e.call(itgRunArgs("fake", "create_issue", map[string]any{"repo": "owner/repo", "title": "t", "body": bearer + " and " + token}))

	itgPending(t, err)
	asked := e.approvals.asked[0]
	assert.Contains(t, asked.Detail, `"body": "`+bearer+" and "+token+`"`, "the detail shows the text as it is sent")
	assert.Contains(t, asked.Summary, "body: "+bearer+" and "+token, "the summary shows the text as it is sent")
	assert.NotContains(t, asked.Detail, "[redacted]")
	assert.NotContains(t, asked.Summary, "[redacted]")
}

// The arguments are shown from their decoded values: a \u escape that spells a readable character is shown as that character, in
// the summary and in the detail, while a character a reader cannot see stays an escape.
func TestIntegrationShowsEscapedReadableTextAsReadableText(t *testing.T) {
	e := newItgEnv(t, newItgFake("fake"))
	raw := `{"action":"run","integration":"fake","operation":"create_issue","arguments":{"repo":"owner/repo","title":"Caf\u00e9 \"ok\" \u202e","body":"l\u00ednea\nsegunda"}}`

	_, err := e.raw(raw)

	itgPending(t, err)
	asked := e.approvals.asked[0]
	assert.Contains(t, asked.Detail, `"title": "Café \"ok\" \u202e"`, "the detail shows the decoded text, the quotes escaped and the hidden character as an escape")
	assert.Contains(t, asked.Detail, `"body": "línea\nsegunda"`, "the detail shows the decoded text with its line break escaped")
	assert.NotContains(t, asked.Detail, `\u00e9`)
	assert.Contains(t, asked.Summary, `title: Café "ok" \u202e`, "the summary shows the decoded text")
	assertNoHiddenRunes(t, asked.Detail)
}

// Arguments that cannot be shown whole are refused before anything is asked: the write does not run and no request is stored.
func TestIntegrationRefusesArgumentsTooLargeToShowWhole(t *testing.T) {
	fake := newItgFake("fake")
	e := newItgEnv(t, fake)

	_, err := e.call(itgRunArgs("fake", "create_issue", map[string]any{"repo": "owner/repo", "title": "t", "body": strings.Repeat("x", 20000)}))

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
	assert.NotErrorIs(t, err, berrors.ErrApprovalPending)
	assert.Empty(t, e.approvals.asked, "nothing is asked")
	assert.Empty(t, fake.runs)
}

// A failure message of an adapter is bounded like a result, so one failing call cannot fill the model's context.
func TestIntegrationFailureMessagesAreBounded(t *testing.T) {
	fake := newItgFake("fake")
	fake.execErr = errors.New(strings.Repeat("e", 200000))
	e := newItgEnv(t, fake)

	_, err := e.call(itgRunArgs("fake", "list_issues", map[string]any{"repo": "o/r"}))

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrIntegrationFailed)
	assert.Less(t, len(err.Error()), 32<<10, "the failure is bounded")
	assert.Contains(t, err.Error(), "truncated", "the cut is said")
}

// A failed check keeps its cause, scrubbed of the credential: the model and the list can tell why an integration is unavailable.
func TestIntegrationKeepsTheCauseOfAFailedCheck(t *testing.T) {
	const token = "ghp_0123456789abcdefABCDEF0123"
	fake := newItgFake("fake")
	fake.secrets = []string{token}
	fake.confErr = errors.New("vendor said 401 for token " + token + ": expired")
	e := newItgEnv(t, fake)
	read := itgRunArgs("fake", "list_issues", map[string]any{"repo": "o/r"})

	_, err := e.call(read)

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrIntegrationUnavailable)
	assert.Contains(t, err.Error(), "vendor said 401", "the cause of the failed check is kept")
	assert.Contains(t, err.Error(), "expired")
	assert.NotContains(t, err.Error(), token)

	out, err := e.call(map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, out, "vendor said 401", "the list says why the integration is left out")
	assert.NotContains(t, out, token)

	fake.confErr = nil
	fake.secretsErr = errors.New("keychain locked: retry later")
	_, err = e.call(read)
	assert.ErrorIs(t, err, berrors.ErrIntegrationUnavailable)
	assert.Contains(t, err.Error(), "keychain locked: retry later", "the cause of the failed credential read is kept")
	assert.Empty(t, fake.runs, "a call whose credentials cannot be checked does not run")
}

// The list can name one integration and returns only it; an unknown id is refused, and a registered integration that is not
// configured says so.
func TestIntegrationsListCanBeNarrowedToOneIntegration(t *testing.T) {
	alpha := newItgFake("alpha")
	beta := newItgFake("beta")
	e := newItgEnv(t, alpha, beta)

	out, err := e.call(map[string]any{"action": "list", "integration": "alpha"})

	require.NoError(t, err)
	assert.Contains(t, out, "integration alpha")
	assert.Contains(t, out, "list_issues [read]")
	assert.NotContains(t, out, "beta", "the other integration is not listed")

	_, err = e.call(map[string]any{"action": "list", "integration": "nope"})
	assert.ErrorIs(t, err, berrors.ErrUnknownIntegration)

	gamma := newItgFake("gamma")
	gamma.configured = false
	unset := newItgEnv(t, gamma)
	out, err = unset.call(map[string]any{"action": "list", "integration": "gamma"})
	require.NoError(t, err)
	assert.Contains(t, out, "integration gamma is not configured")
}

// A list cut to its size says so, and names the way to see the rest.
func TestIntegrationListSaysWhenItIsCutAndHowToNarrowIt(t *testing.T) {
	fake := newItgFake("fake")
	fake.wide = true
	e := newItgEnv(t, fake)

	out, err := e.call(map[string]any{"action": "list"})

	require.NoError(t, err)
	assert.LessOrEqual(t, len(out), 16<<10, "the list is bounded")
	assert.Contains(t, out, "[truncated: ", "the cut is said")
	assert.Contains(t, out, "integration=", "the note says how to list one integration")
}
