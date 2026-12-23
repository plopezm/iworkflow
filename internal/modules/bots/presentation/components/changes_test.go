package components

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The history holds text the bot wrote, so every field is escaped: markup in a memory or a skill shows as text.
func TestChangesScreenKeepsTheStoredTextEscaped(t *testing.T) {
	html := renderComponent(t, Changes(state.ChangesScreen{
		BotID: "bot-a", BotName: "A",
		Rows: []state.ChangeRow{{
			ID: "chg-a", Entity: "memory", Action: "update", Actor: "bot", At: "2026-12-23 10:00",
			Summary: "<script>alert(1)</script>",
			Before:  []state.ChangeField{{Key: "content", Value: "<b>antes</b>"}},
			After:   []state.ChangeField{{Key: "content", Value: "<img src=x onerror=alert(1)>"}},
			CanUndo: true,
		}},
	}))
	assert.Contains(t, html, "&lt;script&gt;alert(1)&lt;/script&gt;")
	assert.Contains(t, html, "&lt;b&gt;antes&lt;/b&gt;")
	assert.Contains(t, html, "&lt;img src=x onerror=alert(1)&gt;")
	assert.NotContains(t, html, "<script>alert(1)")
	assert.NotContains(t, html, "<b>antes")
	assert.NotContains(t, html, "<img src=x")
}

func TestChangesSwapsMorphAndRowsKeepTheirOwnID(t *testing.T) {
	screen := func(rows ...state.ChangeRow) string {
		return renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", BotName: "A", Rows: rows}))
	}
	row := state.ChangeRow{ID: "chg-a", Entity: "memory", Action: "create", Actor: "user", CanUndo: true}
	assertMorphSwaps(t, screen(row))
	assertMorphSwaps(t, renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Rows: []state.ChangeRow{row}, Notice: state.NoticeChangeReverted})))
	assertDistinctStableIDs(t, func(key string) string {
		return screen(state.ChangeRow{ID: key, Entity: "memory", Action: "create", Actor: "user"})
	}, "chg-a", "chg-b", `data-change="`)
}

// Undoing is explicit: the first click opens a panel that says what the undo does; only its own button rewrites the data.
func TestUndoOpensAnInlineConfirmationThatNamesTheEffect(t *testing.T) {
	plain := state.ChangeRow{ID: "chg-a", Entity: "memory", Action: "update", Actor: "bot", CanUndo: true}
	html := renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Rows: []state.ChangeRow{plain}}))
	assert.Contains(t, html, `hx-get="/bots/bot/bot-a/changes/chg-a/confirm"`, "the undo asks first")
	assert.NotContains(t, html, "data-change-confirm", "no confirmation is open until it is asked for")
	assert.NotContains(t, html, `hx-post="/bots/bot/bot-a/changes/chg-a/revert"`, "nothing is undone by the list alone")

	asked := plain
	asked.Confirming = true
	html = renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Rows: []state.ChangeRow{asked}}))
	assert.Contains(t, html, "data-change-confirm-question", "the question carries the focus when it opens")
	assert.Contains(t, html, `hx-post="/bots/bot/bot-a/changes/chg-a/revert"`)
	assert.Contains(t, html, `hx-get="/bots/bot/bot-a/changes/screen"`, "cancelling returns to the list without changing anything")
	assert.Contains(t, html, "The previous text comes back", "the panel says what the undo does")
	assert.NotContains(t, html, `hx-get="/bots/bot/bot-a/changes/chg-a/confirm"`, "an open question does not offer to open itself again")
}

func TestRevertedChangeOffersNoUndo(t *testing.T) {
	reverted := state.ChangeRow{ID: "chg-a", Entity: "skill", Action: "delete", Actor: "user", Reverted: true}
	html := renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Rows: []state.ChangeRow{reverted}}))
	assert.Contains(t, html, "Undone", "a reverted change says so")
	assert.NotContains(t, html, "/confirm", "a reverted change cannot be undone again")
}

func TestEmptyHistoryHasItsHintAndNoRows(t *testing.T) {
	html := renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", BotName: "A"}))
	require.Contains(t, html, "data-bot-changes")
	assert.Contains(t, html, "No changes yet")
	assert.NotContains(t, html, "data-change-rows")
}

func TestChangesProblemsAreExplainedKindly(t *testing.T) {
	conflict := renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Problem: state.ProblemRevertConflict}))
	assert.Contains(t, conflict, "Undo the most recent change on it first")
	assert.NotContains(t, conflict, "conflicts with a later change", "the raw error is not shown for a known refusal")
	assert.Contains(t, renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Problem: state.ProblemChangeReverted})), "This change was already undone.")
	assert.Contains(t, renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a", Problem: state.ProblemChangeNotFound})), "no longer in the history")
}
