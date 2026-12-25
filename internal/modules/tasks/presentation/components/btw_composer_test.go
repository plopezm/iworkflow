package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestComposerWithoutBtwCapabilityRendersNoEntry(t *testing.T) {
	t.Parallel()
	body := renderComposerIn(t, i18n.En, components.Composer(state.ComposerView{TaskID: "t1"}))

	assert.NotContains(t, body, "data-btw-entry")
	assert.NotContains(t, body, "data-btw-form")
	assert.NotContains(t, body, "/tasks/t1/btw")
	assert.NotContains(t, body, "data-btw-mode")
	assert.Contains(t, body, `hx-post="/tasks/t1/messages"`, "the normal form is still there")
}

func TestComposerWithBtwCapabilityRendersTheReadOnlyFormWithoutAButton(t *testing.T) {
	t.Parallel()
	view := state.NewComposerView("", "t1", state.Transcript{}).WithBtw(true)
	body := renderComposerIn(t, i18n.Es, components.Composer(view))

	assert.Contains(t, body, `data-btw-mode="off"`, "the mode starts off")
	assert.NotContains(t, body, "data-btw-entry", "the composer has no /btw button: Alt+B and /btw in the message box enter the mode")
	assert.NotContains(t, body, "btw-entry-row", "no empty row is left where the button was")
	assert.NotContains(t, body, `aria-keyshortcuts="Alt+B"`, "the button is gone with its shortcut label")
	assert.Contains(t, body, `hx-post="/tasks/t1/btw"`)
	assert.Contains(t, body, `hx-target="#btw-result-t1"`)
	assert.Contains(t, body, `id="btw-result-t1"`, "the answer of the question has its own place in the form")
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
	assert.NotContains(t, body, "hx-delete", "leaving the mode cancels nothing")
	assert.Contains(t, body, "Modo btw")
	assert.Contains(t, body, "Solo lectura. El agente no verá estos mensajes.")
	assert.Contains(t, body, `placeholder="Pregunta algo sobre este contexto…"`)
	assert.Contains(t, body, "Preguntar")
	assert.Contains(t, body, "<kbd")
	assert.Contains(t, body, `name="message"`)
	assert.Contains(t, body, `hx-post="/tasks/t1/messages"`, "the normal form stays")
}

func TestTranscriptPanelShowsNoBtwInTheChat(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Task: dto.TaskDTO{ID: "t1"}, CanBtw: true}
	body := renderComposerIn(t, i18n.Es, components.TranscriptPanel(view))

	assert.NotContains(t, body, "btw-")
}
