package components

import (
	"strings"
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

func TestProvidersListAndEditorSitSideBySide(t *testing.T) {
	html := renderES(t, Providers(providersWithOne()))
	split := openingTag(t, html, `data-providers-split`)
	// The split is the last wrapper of the screen: everything after its opening tag is the list and the editor.
	body := html[strings.Index(html, `data-providers-split`):]

	assert.Contains(t, split, "md:grid-cols-", "the list and the editor are two columns on a desktop")
	assert.Contains(t, body, `data-providers-list`, "the list is in the split")
	assert.Contains(t, body, `data-provider-editor`, "the editor is in the split")
}

func TestProviderEditorIsACardAndKeepsItsTarget(t *testing.T) {
	html := renderES(t, Providers(providersWithOne()))
	card := cardOf(t, html, `data-provider-editor`)

	assert.Contains(t, card, `class="sidebar-card-head`, "the editor card has its head")
	assert.Contains(t, html, `id="bots-provider-editor"`, "the editor keeps the id its swaps replace")
}
