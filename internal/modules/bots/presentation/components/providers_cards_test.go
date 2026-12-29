package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The providers screen (S8) is the list and the editor side by side: the list is a card with its new button in the head, and the
// editor is a card of its own, in the second column on a desktop.

func providersWithOne() state.ProvidersScreen {
	return state.ProvidersScreen{Rows: []state.ProviderRow{{ID: "prov-a", Name: "Anthropic", Kind: "anthropic", HasSecret: true}}}
}

func TestProvidersListIsACardWithTheNewButtonInTheHead(t *testing.T) {
	html := renderES(t, Providers(providersWithOne()))
	card := cardOf(t, html, "data-providers-list")

	assert.Contains(t, card, `class="sidebar-card-head`, "the list card has its head")
	assert.Contains(t, card, ">Proveedores de modelos<", "the card is titled with the providers title")
	assert.Contains(t, card, "Nuevo proveedor", "the new button sits in the card")
	assert.Contains(t, card, `data-provider="prov-a"`, "the provider is a row of the card")
}

func TestProvidersListShowsNoForm(t *testing.T) {
	html := renderES(t, Providers(providersWithOne()))

	assert.NotContains(t, html, `data-provider-editor`, "no form sits beside the list")
	assert.NotContains(t, html, `data-provider-form`)
}

func TestProviderEditorIsACardAndKeepsItsTarget(t *testing.T) {
	view := providersWithOne()
	view.Editor = &state.ProviderForm{}
	html := renderES(t, Providers(view))
	card := cardOf(t, html, `data-provider-editor`)

	assert.Contains(t, card, `class="sidebar-card-head`, "the editor card has its head")
	assert.Contains(t, html, `id="bots-provider-editor"`, "the editor keeps its id")
	assert.Contains(t, html, `data-provider-editor-cancel`, "a new provider can be cancelled")
	assert.NotContains(t, html, `data-providers-list`, "the form replaces the list")
}
