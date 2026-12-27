package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The session fragment of a subscription provider (S2-S4): its state, the sign-in link and code field while it runs, and a
// refresh that polls only while the sign-in runs and morphs the whole fragment.

func sessionOf(sessionState string) state.ProviderSession {
	return state.ProviderSession{ProviderID: "cc", State: sessionState}
}

// The listener of the session stays on the page: it polls its own URL, filtered to a running sign-in, and morphs its body inside.
func TestSessionListenerPollsWhileSigningInAndMorphsItsBody(t *testing.T) {
	html := renderES(t, ProviderSession(state.ProviderSession{ProviderID: "cc", State: state.SessionSigningIn, URL: "https://claude.ai/oauth/x", AcceptsCode: true}))

	assert.Contains(t, html, `id="`+sessionID("cc")+`"`, "the listener has the id the actions replace")
	assert.Contains(t, html, `hx-get="/bots/providers/cc/session"`)
	assert.Contains(t, html, `hx-trigger="every 2s [this.querySelector(&#39;.session-signing-in&#39;) !== null]"`, "the filter returns a boolean")
	assert.Contains(t, html, `hx-swap="morph:innerHTML"`, "the listener is never replaced, only its body morphs")
	assert.Contains(t, html, `hx-sync="this:drop"`, "a poll that finds the previous one in flight is dropped: replace would abort a slow status probe and the poll would never end")
	assert.Contains(t, html, `hx-disinherit="hx-swap"`, "the controls inside do not inherit the swap")
	assert.Contains(t, html, `class="session-signing-in"`, "the body carries the marker the poll filter looks for")
	assert.Contains(t, html, `href="https://claude.ai/oauth/x"`, "the link the CLI printed is offered")
	assert.Contains(t, html, "Iniciando sesión", "the state is named")
}

// The actions answer the body, which morphs inside the listener: no action replaces the listener.
func TestSessionActionsAnswerTheBodyInsideTheListener(t *testing.T) {
	html := renderES(t, ProviderSession(state.ProviderSession{ProviderID: "cc", State: state.SessionSigningIn, AcceptsCode: true}))
	assert.Contains(t, html, `hx-target="#`+sessionID("cc")+`" hx-swap="morph:innerHTML"`)
	assert.NotContains(t, html, "morph:outerHTML")
}

func TestSigningInShowsTheCodeFieldOnlyWhenTheCLIAcceptsOne(t *testing.T) {
	withCode := renderES(t, ProviderSession(state.ProviderSession{ProviderID: "cc", State: state.SessionSigningIn, AcceptsCode: true}))
	assert.Contains(t, withCode, `name="code"`)
	assert.Contains(t, withCode, `data-login-code`, "the code field is kept while it has focus")
	assert.Contains(t, withCode, `hx-post="/bots/providers/cc/session/code"`)
	assert.Contains(t, withCode, `hx-swap="morph:innerHTML"`)

	withoutCode := renderES(t, ProviderSession(state.ProviderSession{ProviderID: "cc", State: state.SessionSigningIn}))
	assert.NotContains(t, withoutCode, `name="code"`)
}

func TestSigningInOffersToCancelButNotToSignInAgain(t *testing.T) {
	html := renderES(t, ProviderSession(sessionOf(state.SessionSigningIn)))
	assert.Contains(t, html, `hx-post="/bots/providers/cc/session/cancel"`)
	assert.NotContains(t, html, `hx-post="/bots/providers/cc/session/login"`)
}

func TestNotConnectedAndFailedOfferToSignInWithTheirOwnLabel(t *testing.T) {
	notConnected := renderES(t, ProviderSession(sessionOf(state.SessionNotConnected)))
	assert.Contains(t, notConnected, `hx-post="/bots/providers/cc/session/login"`)
	assert.Contains(t, notConnected, "Iniciar sesión")
	assert.NotContains(t, notConnected, `class="session-signing-in"`, "a state that waits for the user has no marker, so the poll sends nothing")

	failed := renderES(t, ProviderSession(sessionOf(state.SessionFailed)))
	assert.Contains(t, failed, "Volver a iniciar sesión", "a failed sign-in is offered again")
	assert.Contains(t, failed, "El inicio de sesión falló")
}

func TestConnectedAndMissingCLIOfferNoSignIn(t *testing.T) {
	for _, sessionState := range []string{state.SessionConnected, state.SessionNotInstalled} {
		html := renderES(t, ProviderSession(sessionOf(sessionState)))
		assert.NotContains(t, html, `/session/login`, "state %s starts nothing", sessionState)
		assert.NotContains(t, html, `class="session-signing-in"`, "state %s has no marker, so the poll sends nothing", sessionState)
	}
	assert.Contains(t, renderES(t, ProviderSession(sessionOf(state.SessionConnected))), "Sesión iniciada")
	assert.Contains(t, renderES(t, ProviderSession(sessionOf(state.SessionNotInstalled))), "no está instalado")
}

func TestSessionFailureIsShownNeverTheCLIOutput(t *testing.T) {
	view := state.ProviderSession{ProviderID: "cc", State: state.SessionFailed, Failure: "the CLI session could not be read"}
	html := renderES(t, ProviderSession(view))
	assert.Contains(t, html, "could not be read")
}

// The editor of a subscription provider offers no credential, base URL or key field (S5): the fieldset is hidden and disabled,
// so nothing of it is sent. Other kinds keep their fields.
func TestSubscriptionEditorOffersNoCredentialField(t *testing.T) {
	html := renderES(t, ProviderEditor(state.ProviderForm{Kind: "claude-code"}))
	fieldset := strings.SplitN(strings.SplitN(html, "data-provider-api", 2)[1], "</fieldset>", 2)[0]
	assert.Contains(t, fieldset, "hidden")
	assert.NotContains(t, fieldset, "disabled", "the fields stay submitted: the domain still refuses a token credential on the switch")
	assert.Contains(t, fieldset, `name="credential"`)
	assert.Contains(t, fieldset, `name="secret"`, "the fields are kept in the page, hidden, as the MCP editor keeps its fields")
}

func TestApiEditorKeepsItsCredentialFields(t *testing.T) {
	html := renderES(t, ProviderEditor(state.ProviderForm{Kind: "openai"}))
	fieldset := strings.SplitN(strings.SplitN(html, "data-provider-api", 2)[1], "</fieldset>", 2)[0]
	assert.NotContains(t, fieldset, "hidden")
	assert.NotContains(t, fieldset, "disabled")
}
