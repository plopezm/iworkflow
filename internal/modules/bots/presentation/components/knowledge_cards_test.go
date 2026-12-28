package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The knowledge tab (S7) is the card language of the bots: the memory and the skills are cards. Each has its title and its
// new button in the head, its rows in the body, and an editor opened from it is a card too.

func TestMemoryIsACardWithItsNewButtonInTheHead(t *testing.T) {
	html := renderES(t, Memory(state.MemoryScreen{BotID: "bot-a", BotName: "Atlas", Rows: []state.MemoryRow{
		{ID: "m1", Content: "El equipo despliega los martes.", UpdatedAt: "hoy"},
	}}))
	card := cardOf(t, html, "data-memory-rows")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, ">Memoria<", "the card is titled Memoria")
	assert.Contains(t, card, "Nuevo recuerdo", "the new button sits in the card")
	assert.Contains(t, card, `data-memory="m1"`, "the memory is a row of the card")
}

func TestMemoryEditorOpensAsACard(t *testing.T) {
	html := renderES(t, Memory(state.MemoryScreen{BotID: "bot-a", BotName: "Atlas", Editor: &state.MemoryForm{Content: "texto"}}))
	card := cardOf(t, html, "data-memory-editor")

	assert.Contains(t, card, `class="sidebar-card-head`, "the editor card has its head")
	assert.Contains(t, card, `name="content"`, "the editor keeps its content field")
}

func TestSkillsIsACardWithItsNewButtonInTheHead(t *testing.T) {
	html := renderES(t, Skills(state.SkillsScreen{BotID: "bot-a", BotName: "Atlas", Rows: []state.SkillRow{
		{Name: "revisar-webhooks", Kind: "markdown", Description: "Comprueba firma", Instructions: "1. Validar."},
	}}))
	card := cardOf(t, html, "data-skill-rows")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, ">Skills<", "the card is titled Skills")
	assert.Contains(t, card, "Nueva skill", "the new button sits in the card")
	assert.Contains(t, card, `data-skill="revisar-webhooks"`, "the skill is a row of the card")
}

func TestSkillEditorOpensAsACard(t *testing.T) {
	html := renderES(t, Skills(state.SkillsScreen{BotID: "bot-a", BotName: "Atlas", Editor: &state.SkillForm{Name: "x"}}))
	card := cardOf(t, html, "data-skill-editor")

	assert.Contains(t, card, `class="sidebar-card-head`, "the editor card has its head")
}
