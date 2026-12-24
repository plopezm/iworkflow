package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// A change made on a bot's page refreshes the list's rows out of band, by morph, so the list the dock kept shows the new name
// or no longer shows a deleted bot. The list shows the rows in the container the refresh replaces.
func TestBotDetailAnswerRefreshesTheListRowsOutOfBandByMorph(t *testing.T) {
	html := renderComponent(t, BotDetailAnswer(
		state.BotDetail{ID: "bot-a", Bot: state.BotView{ID: "bot-a", Name: "Renombrado"}},
		[]state.BotView{{ID: "bot-a", Name: "Renombrado"}, {ID: "bot-b", Name: "Otro"}},
	))
	assert.Contains(t, html, `id="bots-rows"`)
	assert.Contains(t, html, `hx-swap-oob="morph"`)
	assert.Contains(t, html, "Renombrado")
	assert.Contains(t, html, "Otro")
}

// The list's own rows carry the same id, so the refresh replaces them in place, and they are not out of band themselves.
func TestBotsListRowsKeepTheContainerTheRefreshReplaces(t *testing.T) {
	html := renderComponent(t, Bots(state.BotsScreen{Rows: []state.BotView{{ID: "bot-a", Name: "A"}}}))
	assert.Contains(t, html, `id="bots-rows"`)
	assert.NotContains(t, html, `hx-swap-oob`)
}

// A refresh of an empty list still replaces the rows: a deleted last bot leaves the container empty, not stale.
func TestBotDetailAnswerRefreshesAnEmptyListToo(t *testing.T) {
	html := renderComponent(t, BotDetailAnswer(state.BotDetail{Deleted: true}, nil))
	assert.Contains(t, html, `id="bots-rows"`)
	assert.Contains(t, html, `hx-swap-oob="morph"`)
}
