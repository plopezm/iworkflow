package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The history tab (S7) is the changes card: its title in the head, its changes in the body, and the undo question of a change
// inside the same card. The history keeps its heading as the focus target of its tab.

func changesWithOneUndo() state.ChangesScreen {
	return state.ChangesScreen{BotID: "bot-a", BotName: "Atlas", Rows: []state.ChangeRow{
		{ID: "c1", Entity: "memory", Action: "update", Actor: "bot", At: "hoy 09:20", Summary: "El equipo despliega los martes.", CanUndo: true,
			Before: []state.ChangeField{{Key: "content", Value: "lunes"}}, After: []state.ChangeField{{Key: "content", Value: "martes"}}},
	}}
}

func TestChangesAreACardWithTitleInTheHead(t *testing.T) {
	html := renderES(t, Changes(changesWithOneUndo()))
	card := cardOf(t, html, "data-change-rows")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, ">Historial de cambios<", "the card is titled with the history title")
	assert.Contains(t, card, `data-change="c1"`, "the change is a row of the card")
	assert.Contains(t, html, `data-changes-heading`, "the heading keeps its focus hook")
}

func TestUndoQuestionOpensInsideTheChangesCard(t *testing.T) {
	view := changesWithOneUndo()
	view.Rows[0].Confirming = true
	html := renderES(t, Changes(view))
	card := cardOf(t, html, "data-change-confirm")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card keeps its head while the undo asks")
	assert.Contains(t, card, `data-change-undo`, "the confirm button keeps its hook")
}
