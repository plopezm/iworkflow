package components

import (
	"bytes"
	"context"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// renderComponentIn renders a component in one language, as the page does once the language is chosen.
func renderComponentIn(t *testing.T, locale i18n.Locale, component templ.Component) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
	var buf bytes.Buffer
	require.NoError(t, component.Render(ctx, &buf))
	return buf.String()
}

// The first-run dialog is asked once the page is shown. Its placeholder replaces itself with outerHTML, the exception the
// agents guide allows for placeholders: htmx only processes the triggers of the new element.
func TestSearchConsentPlaceholderLoadsTheDialogOnce(t *testing.T) {
	html := renderComponent(t, SearchConsentPlaceholder())
	assert.Contains(t, html, `id="bots-search-consent-slot"`)
	assert.Contains(t, html, `hx-get="/bots/search-consent/prompt"`)
	assert.Contains(t, html, `hx-trigger="load"`)
	assert.Contains(t, html, `hx-swap="outerHTML"`)
}

// While an earlier question is open, the slot waits for its answer: the mode prompt's (sent by web/static/js/first_run.js) or an
// agent's. Nothing is shown until then.
func TestSearchConsentWaitingSlotListensForTheEarlierAnswers(t *testing.T) {
	html := renderComponent(t, SearchConsentWaiting())
	assert.Contains(t, html, `id="bots-search-consent-slot"`)
	assert.Contains(t, html, `hx-get="/bots/search-consent/prompt"`)
	assert.Contains(t, html, `hx-trigger="`+state.FirstRunAnsweredEvent+` from:body, `+state.AgentChosenEvent+` from:body"`)
	assert.NotContains(t, html, `role="dialog"`)
}

// The dialog says what installing does, in both languages, and both buttons store the answer. Python is downloaded only
// when the machine has none usable, and the dialog says how big that download is.
func TestSearchConsentDialogSaysWhatInstallingDoes(t *testing.T) {
	cases := map[i18n.Locale][]string{
		i18n.En: {"Install the local web search?", "SearXNG and its Python packages with pip", "170 MB of disk", "95 MB of RAM", "Python is downloaded too", "about 32 MB", "Python 3.10 or newer with venv", "a network connection", "the first time a bot with web access needs it", "Bots &gt; Web search", "Install", "Not now"},
		i18n.Es: {"¿Instalar la búsqueda web local?", "SearXNG y sus paquetes de Python con pip", "170 MB de disco", "95 MB de RAM", "también se descarga Python", "unos 32 MB", "Python 3.10 o más nuevo con venv", "conexión de red", "la primera vez que un bot con acceso web la necesite", "Bots &gt; Búsqueda web", "Instalar", "Ahora no"},
	}
	for locale, wants := range cases {
		t.Run(locale.Code(), func(t *testing.T) {
			html := renderComponentIn(t, locale, SearchConsentPrompt())
			for _, want := range wants {
				assert.Contains(t, html, want)
			}
			assert.NotContains(t, html, "python3", "the dialog does not ask for a python3 of the user")
			assert.Contains(t, html, `hx-post="/bots/search-consent"`)
			assert.Contains(t, html, `hx-target="#bots-search-consent"`)
			assert.Contains(t, html, `hx-swap="outerHTML"`, "the answer removes the dialog")
			assert.Contains(t, html, `enabled&#34;:&#34;1`, "Install stores a yes")
			assert.Contains(t, html, `enabled&#34;:&#34;0`, "Not now stores a no")
		})
	}
}

// The web search tab turns the managed instance on when it is not enabled, and off otherwise. Both swap the whole screen with
// morph, like the rest of the tab.
func TestWebSearchTabTogglesTheLocalSearch(t *testing.T) {
	cases := map[string]struct {
		instance state.SearchInstance
		post     string
		label    string
	}{
		"not enabled": {state.SearchInstance{Phase: state.SearchNotEnabled}, "/bots/web/local/enable", "Turn on the local search"},
		"running":     {runningInstance, "/bots/web/local/disable", "Turn off the local search"},
		"off":         {state.SearchInstance{Phase: state.SearchOff}, "/bots/web/local/disable", "Turn off the local search"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// The answer is what the toggle shows: yes for every phase but not enabled.
			html := renderComponent(t, WebSearch(state.WebScreen{Instance: tc.instance, LocalOn: tc.instance.Phase != state.SearchNotEnabled}))
			assertMorphSwaps(t, html)
			assert.Contains(t, html, `hx-post="`+tc.post+`"`)
			assert.Contains(t, html, tc.label)
		})
	}
}

// With a saved provider and no yes, going back to the automatic search would search nowhere: the tab offers turning web search off.
func TestWebSearchTabOffersTurningOffWhenNoAutomaticSearchIsOn(t *testing.T) {
	html := renderComponent(t, WebSearch(state.WebScreen{
		Settings: state.WebSearchForm{Configured: true, Provider: "searxng"},
		Instance: state.SearchInstance{Phase: state.SearchNotEnabled},
	}))
	assert.Contains(t, html, "Turn web search off")
	assert.NotContains(t, html, "Use the automatic local search")
}

// The toggle shows the stored answer: while the supervisor has not read a new answer yet, the phase still says the old state.
func TestWebSearchTabTogglesFromTheStoredAnswerNotThePhase(t *testing.T) {
	on := renderComponent(t, WebSearch(state.WebScreen{LocalOn: true, Instance: state.SearchInstance{Phase: state.SearchNotEnabled}}))
	assert.Contains(t, on, `hx-post="/bots/web/local/disable"`)
	assert.Contains(t, on, "Turn off the local search")

	off := renderComponent(t, WebSearch(state.WebScreen{LocalOn: false, Instance: runningInstance}))
	assert.Contains(t, off, `hx-post="/bots/web/local/enable"`)
	assert.Contains(t, off, "Turn on the local search")
}

func TestWebSearchTabHasNoLocalToggleWhenTheInstanceIsDisabled(t *testing.T) {
	html := renderComponent(t, WebSearch(state.WebScreen{Instance: disabledInstance}))
	assert.NotContains(t, html, "/bots/web/local/")
}

func TestNotEnabledInstanceSaysItIsOnlyInstalledOnYes(t *testing.T) {
	html := renderComponent(t, WebInstanceStatus(state.SearchInstance{Phase: state.SearchNotEnabled}))
	assert.Contains(t, html, `data-web-phase="not_enabled"`)
	assert.Contains(t, html, "not enabled")
	assert.Contains(t, html, "only after you turn it on")
}
