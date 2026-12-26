package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The managed search instance is shown on the web search tab in its own element, which refreshes itself. The refresh only
// replaces that element's content, so the form beside it is never rendered again.

var (
	runningInstance  = state.SearchInstance{Phase: state.SearchRunning, URL: "http://127.0.0.1:4100"}
	disabledInstance = state.SearchInstance{Phase: state.SearchDisabled}
)

func TestWebInstanceShowsEachPhase(t *testing.T) {
	cases := []struct {
		name     string
		instance state.SearchInstance
		want     string
	}{
		{"off", state.SearchInstance{Phase: state.SearchOff}, "not running"},
		{"disabled", disabledInstance, "IWF_SEARXNG"},
		{"installing", state.SearchInstance{Phase: state.SearchInstalling}, "installing"},
		{"starting", state.SearchInstance{Phase: state.SearchStarting}, "starting"},
		{"running", runningInstance, "running at http://127.0.0.1:4100"},
		{"failed", state.SearchInstance{Phase: state.SearchFailed, Detail: "no network"}, "failed: no network"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			html := renderComponent(t, WebInstanceStatus(tc.instance))
			assert.Contains(t, html, tc.want)
			assert.Contains(t, html, `data-web-phase="`+string(tc.instance.Phase)+`"`)
		})
	}
}

func TestWebInstanceRefreshesOnlyItsContentWithMorph(t *testing.T) {
	html := renderComponent(t, WebInstance(runningInstance))
	assertMorphSwaps(t, html)
	assert.Contains(t, html, `id="bots-web-instance"`)
	assert.Contains(t, html, `hx-get="/bots/web/status"`)
	assert.Contains(t, html, `hx-trigger="every 3s"`)
	assert.Contains(t, html, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
}

func TestWebInstanceStatusIsOnlyTheContent(t *testing.T) {
	html := renderComponent(t, WebInstanceStatus(runningInstance))
	assert.NotContains(t, html, "<form")
	assert.NotContains(t, html, "<section")
	assert.NotContains(t, html, "bots-web-instance", "the refresh must not nest the listener it replaces")
}

func TestWebSearchKeepsTheInstanceAsOneListener(t *testing.T) {
	html := renderComponent(t, WebSearch(state.WebScreen{Instance: runningInstance}))
	assert.Equal(t, 1, countOf(html, `id="bots-web-instance"`))
	assert.Equal(t, 1, countOf(html, `hx-get="/bots/web/status"`))
	assertMorphSwaps(t, html)
}

func TestSavedProviderSaysTheManagedInstanceIsNotUsed(t *testing.T) {
	saved := state.WebSearchForm{Configured: true, Provider: "brave"}
	const note = "is not used while a provider is saved"

	withInstance := renderComponent(t, WebSearch(state.WebScreen{Settings: saved, Instance: runningInstance}))
	assert.Contains(t, withInstance, note)
	assert.Contains(t, withInstance, "On · Brave Search")

	disabled := renderComponent(t, WebSearch(state.WebScreen{Settings: saved, Instance: disabledInstance}))
	assert.NotContains(t, disabled, note, "with the managed instance off there is nothing to say")
}

func TestWebSearchWithoutProviderSaysItIsAutomatic(t *testing.T) {
	auto := renderComponent(t, WebSearch(state.WebScreen{Instance: runningInstance}))
	assert.Contains(t, auto, "Automatic:")
	assert.NotContains(t, auto, "no provider is saved", "the old wording said that no provider meant off")

	off := renderComponent(t, WebSearch(state.WebScreen{Instance: disabledInstance}))
	assert.Contains(t, off, "Off: the bots cannot search the web.")
}

func TestAddressHintSaysTheProviderReplacesTheLocalInstance(t *testing.T) {
	html := renderComponent(t, WebSearch(state.WebScreen{Instance: runningInstance}))
	assert.Contains(t, html, "replaces the local instance")
}

func TestTurnOffReturnsToTheAutomaticSearchWhenTheInstanceIsEnabled(t *testing.T) {
	saved := state.WebSearchForm{Configured: true, Provider: "brave"}

	enabled := renderComponent(t, WebSearch(state.WebScreen{Settings: saved, Instance: runningInstance}))
	assert.Contains(t, enabled, "Use the automatic local search")
	assert.Contains(t, enabled, `hx-confirm="Stop using this provider and go back to the automatic local search for every bot?"`)
	assert.NotContains(t, enabled, "Turn web search off")

	disabled := renderComponent(t, WebSearch(state.WebScreen{Settings: saved, Instance: disabledInstance}))
	assert.Contains(t, disabled, "Turn web search off")
	assert.Contains(t, disabled, `hx-confirm="Turn web search off for every bot?"`)
}

func TestTurnOffNoticeSaysWhatItDid(t *testing.T) {
	enabled := renderComponent(t, WebSearch(state.WebScreen{Notice: state.NoticeWebDeleted, Instance: runningInstance}))
	assert.Contains(t, enabled, "Back to the automatic local search.")
	assert.NotContains(t, enabled, "Web search is off.")

	disabled := renderComponent(t, WebSearch(state.WebScreen{Notice: state.NoticeWebDeleted, Instance: disabledInstance}))
	assert.Contains(t, disabled, "Web search is off.")
}

// countOf counts the occurrences of sub in s, so a test can require one element of a kind.
func countOf(s string, sub string) int {
	return strings.Count(s, sub)
}
