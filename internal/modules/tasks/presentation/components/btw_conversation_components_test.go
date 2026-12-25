package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// twoTurns is a conversation of two turns: the first answered, the second being written.
func twoTurns() state.BtwConversationView {
	return state.BtwConversationView{ID: "q1", AskedAt: "2026-12-22 10:15", Turns: []state.BtwTurnView{
		{Question: "¿Qué cambió?", Answer: "Se añadió el login.", Status: state.BtwDone},
		{Question: "¿Y los tests?", Answer: "Sí", Status: state.BtwStreaming},
	}}
}

// The window shows every turn of its conversation, oldest first, and the box that asks a follow-up.
func TestBtwWindowShowsEveryTurnAndTheFollowUpBox(t *testing.T) {
	t.Parallel()
	page := state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: twoTurns(), Found: true, CanAsk: true}

	html := renderIn(t, i18n.En, components.BtwQuestionBody(page))

	first := strings.Index(html, "¿Qué cambió?")
	second := strings.Index(html, "¿Y los tests?")
	require.NotEqual(t, -1, first)
	require.NotEqual(t, -1, second)
	assert.Less(t, first, second, "the turns read oldest first")
	assert.Contains(t, html, `hx-post="/tasks/`+editTaskID+`/questions/q1/ask?scope=s1"`, "the box posts the follow-up of its conversation")
	assert.Contains(t, html, `data-btw-form`)
	assert.Contains(t, html, `data-btw-input`)
}

// Only the turns refresh: the box, its text and its notice are outside the element that morphs, so a refresh while the answer
// streams does not clear what the reader types.
func TestBtwWindowKeepsTheBoxOutOfTheRefreshingTurns(t *testing.T) {
	t.Parallel()
	page := state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: twoTurns(), Found: true, CanAsk: true}

	html := renderIn(t, i18n.En, components.BtwQuestionBody(page))

	turnsStart := strings.Index(html, `<section id="btw-turns-s1"`)
	turnsEnd := strings.Index(html, "</section>")
	require.NotEqual(t, -1, turnsStart)
	require.Greater(t, turnsEnd, turnsStart)
	turns := html[turnsStart:turnsEnd]
	assert.NotContains(t, turns, "<form", "the refreshing element holds no form")
	assert.NotContains(t, turns, "data-btw-input", "the typed text lives outside the refreshing element")
	assert.Contains(t, turns, `hx-swap="morph:outerHTML"`, "the turns refresh with a morph (AGENTS.md 3.5)")
	assert.Contains(t, turns, `every 600ms`, "a streaming turn polls the turns")
	assert.Contains(t, html[turnsEnd:], `id="btw-notice-s1"`, "the notice of the box is outside the turns too")
}

// A refused follow-up answers its notice, with the same morph rule as the ask box, and the notice names the reason.
func TestBtwFollowUpNoticeShowsTheRefusalWithAMorph(t *testing.T) {
	t.Parallel()

	html := renderIn(t, i18n.En, components.BtwFollowUpNotice("s1", "A btw answer is still being written."))

	assert.Contains(t, html, `id="btw-notice-s1"`)
	assert.Contains(t, html, "A btw answer is still being written.")
}

// The box shows its refusal in its own notice: the form targets the notice and swaps it with a morph.
func TestBtwFollowUpFormTargetsItsNoticeWithAMorph(t *testing.T) {
	t.Parallel()
	page := state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: twoTurns(), Found: true, CanAsk: true}

	html := renderIn(t, i18n.En, components.BtwQuestionBody(page))

	assert.Contains(t, html, `hx-target="#btw-notice-s1"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
}

// A task that takes no btw questions keeps the window and its turns, and says why it asks nothing.
func TestBtwWindowWithoutAskOffersNoBoxAndSaysWhy(t *testing.T) {
	t.Parallel()
	page := state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: twoTurns(), Found: true, CanAsk: false}

	html := renderIn(t, i18n.En, components.BtwQuestionBody(page))

	assert.NotContains(t, html, "data-btw-form")
	assert.Contains(t, html, "¿Qué cambió?")
	assert.Contains(t, html, "New questions are asked from a running task")
}

// A conversation card names its first question and shows the status of its newest turn.
func TestBtwConversationCardShowsItsNewestTurn(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwConversationView{twoTurns()}, true)

	html := renderIn(t, i18n.En, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, "¿Qué cambió?", "the card names the conversation by its first question")
	assert.Contains(t, html, "Answering", "the newest turn is still being written")
	assert.Equal(t, 1, strings.Count(html, `<li class="contents"`), "one card per conversation")
}
