package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The settings of a bot (S8) are the bot form open, in two columns, with the status next to the name, then the network
// exceptions card and the deletion card. The form is what the tab shows: a bot's settings are edited in place.

// between returns the markup from the start marker up to the end marker.
func between(t *testing.T, html string, start string, end string) string {
	t.Helper()
	from := strings.Index(html, start)
	require.GreaterOrEqual(t, from, 0, "no element carries %s", start)
	to := strings.Index(html[from:], end)
	require.GreaterOrEqual(t, to, 0, "%s does not follow %s", end, start)
	return html[from : from+to]
}

func settingsOfBot() state.BotDetail {
	return state.BotDetail{
		ID:  "bot-a",
		Bot: state.BotView{ID: "bot-a", Name: "Atlas", ChatProvider: "anthropic", ChatModel: "claude-sonnet-5-5", Workdir: "/code/pagos", SystemPrompt: "Eres un revisor."},
		Editor: &state.BotForm{Existing: true, Name: "Atlas", SystemPrompt: "Eres un revisor.", ChatModel: "claude-sonnet-5-5", Workdir: "/code/pagos",
			Toolsets: []state.ToolsetOption{{Value: "files", Checked: true}}},
	}
}

func TestSettingsShowsTheBotFormOpenWithoutASummary(t *testing.T) {
	html := renderES(t, BotDetail(settingsOfBot()))

	assert.Contains(t, html, `data-bot-editor`, "the bot form is open")
	assert.NotContains(t, html, `data-bot-summary`, "the tab shows the form, not a summary of it")
}

func TestBotFormPutsTheStatusNextToTheName(t *testing.T) {
	html := renderES(t, BotDetail(settingsOfBot()))
	head := between(t, html, `data-bot-editor-head`, `data-bot-editor-fields`)

	assert.Contains(t, head, `name="name"`, "the name is in the head row")
	assert.Contains(t, head, `name="status"`, "the status is in the head row, next to the name")
	assert.NotContains(t, head, `name="system_prompt"`, "the prompt is below the head row")
	assert.Contains(t, openingTag(t, html, `data-bot-editor-head`), "md:grid-cols-", "the name and the status sit in columns")
}

func TestBotFormFieldsAreInTwoColumns(t *testing.T) {
	html := renderES(t, BotDetail(settingsOfBot()))
	fields := openingTag(t, html, `data-bot-editor-fields`)

	assert.Contains(t, fields, "md:grid-cols-2", "the rest of the form is in two columns on a desktop")
	assert.Contains(t, html, `name="system_prompt"`, "the prompt is still a field of the form")
	assert.Contains(t, html, `name="workdir"`, "the workdir is still a field of the form")
}

func TestSettingsExceptionsAreACard(t *testing.T) {
	view := settingsOfBot()
	html := renderES(t, BotDetail(view))
	card := cardOf(t, html, "data-bot-exceptions")

	assert.Contains(t, card, `class="sidebar-card-head`, "the exceptions card has its head")
	assert.Contains(t, card, ">Excepciones de red<", "the card is titled Excepciones de red")
	assert.Contains(t, card, "data-bot-exception-form", "the add form is in the card")
}

func TestSettingsDeletionIsItsOwnCardWithItsConfirmation(t *testing.T) {
	html := renderES(t, BotDetail(settingsOfBot()))
	card := cardOf(t, html, "data-bot-delete")

	assert.Contains(t, card, `class="sidebar-card-head`, "the deletion card has its head")
	assert.Contains(t, card, ">Eliminar bot<", "the card is titled Eliminar bot")
	assert.Contains(t, card, `hx-post="`+state.BotDeleteURL("bot-a")+`"`, "the deletion posts to the bot's delete route")
	assert.Contains(t, card, "hx-confirm=", "the deletion still asks first")
}

func TestSettingsCancelReturnsToTheBotsInTheShell(t *testing.T) {
	html := renderES(t, BotDetail(settingsOfBot()))
	cancel := openingTag(t, html, `data-bot-editor-cancel`)

	assert.Contains(t, cancel, `hx-get="`+state.SectionPath(state.SectionBots)+`"`, "cancel goes back to the bots section")
	assert.Contains(t, cancel, `hx-target="closest [data-bots-shell]"`, "the shell answers the cancel, not the form's host")
}
