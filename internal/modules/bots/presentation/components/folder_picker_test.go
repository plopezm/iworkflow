package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// Two bot forms open in two tabs of the dock never share a DOM id: the workdir field and the picker of each form are its own.
func TestEachBotFormHasItsOwnWorkdirAndPicker(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p", Name: "Proveedor"}}
	html := renderEditor(t, state.BotForm{Workdir: "/work"}, providers, "bot-a")

	assert.Contains(t, html, `id="`+domID("bot-workdir", "bot-a")+`"`, "the workdir field is the form's own")
	assert.NotContains(t, html, `id="bot-workdir"`, "no static workdir id is shared between forms")
	assert.Contains(t, html, `id="`+domID("bot-folder-picker", "bot-a")+`"`, "the picker container is the form's own")
	assert.NotContains(t, html, `id="bot-folder-picker"`)
}

// The stored bot's form, like the new one, offers the choose button of its assigned directory, wired to its own field.
func TestStoredBotFormOffersItsChooseButton(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p", Name: "Proveedor"}}
	html := renderEditor(t, state.BotForm{Existing: true, Workdir: "/work"}, providers, "bot-a")

	assert.Contains(t, html, "Choose…", "the stored bot's form has its choose button")
	assert.Contains(t, html, `hx-include="#`+domID("bot-workdir", "bot-a")+`"`, "the button sends the form's own field")
}
