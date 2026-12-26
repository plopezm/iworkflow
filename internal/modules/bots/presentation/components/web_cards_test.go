package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The web search tab (S8) is one card: its title and its status in the head, the turn-off action in the head too, and the
// settings form in the body. The key is still never rendered.

func TestWebSearchIsOneCardWithItsStatusAndTurnOff(t *testing.T) {
	view := state.WebScreen{Settings: state.WebSearchForm{Configured: true, Provider: "searxng", BaseURL: "localhost:8888", HasKey: true}}
	html := renderES(t, WebSearch(view))
	card := cardOf(t, html, "data-web-form")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, ">Búsqueda web<", "the card is titled Búsqueda web")
	assert.Contains(t, card, `hx-post="`+state.WebDeletePath+`"`, "turning off is in the card")
	assert.Contains(t, card, "hx-confirm=", "turning off still asks first")
}

func TestWebSearchFormKeepsItsKeyFieldEmpty(t *testing.T) {
	view := state.WebScreen{Settings: state.WebSearchForm{Configured: true, Provider: "searxng", HasKey: true}}
	html := renderES(t, WebSearch(view))

	assert.Contains(t, html, `name="api_key"`, "the key field is still there")
	assert.NotContains(t, html, `value="secret`, "a stored key is never rendered")
}
