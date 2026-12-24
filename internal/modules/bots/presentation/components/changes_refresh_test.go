package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// A change of a bot's memory or skills made on another tab refreshes the history out of band, by morph, so a history that is
// already open shows the change. The answers of those changes carry the refresh with their own tab.
func TestMemoryAnswerRefreshesTheOpenHistoryOutOfBandByMorph(t *testing.T) {
	html := renderComponent(t, MemoryAnswer(state.MemoryScreen{BotID: "bot-a"}, state.ChangesScreen{BotID: "bot-a"}, true))
	assert.Contains(t, html, `id="`+state.BotChangesHostID("bot-a")+`"`)
	assert.Contains(t, html, `hx-swap-oob="morph"`)
	assert.Contains(t, html, `data-bot-memory`)
}

func TestSkillsAnswerRefreshesTheOpenHistoryOutOfBandByMorph(t *testing.T) {
	html := renderComponent(t, SkillsAnswer(state.SkillsScreen{BotID: "bot-a"}, state.ChangesScreen{BotID: "bot-a"}, true))
	assert.Contains(t, html, `id="`+state.BotChangesHostID("bot-a")+`"`)
	assert.Contains(t, html, `hx-swap-oob="morph"`)
	assert.Contains(t, html, `data-bot-skills`)
}

// A page with no history open gets the answer without the history: there is no target for an out-of-band element.
func TestAnswersOfAPageWithoutAnOpenHistoryCarryNoHistory(t *testing.T) {
	memory := renderComponent(t, MemoryAnswer(state.MemoryScreen{BotID: "bot-a"}, state.ChangesScreen{BotID: "bot-a"}, false))
	assert.Contains(t, memory, `data-bot-memory`)
	assert.NotContains(t, memory, `hx-swap-oob`)
	assert.NotContains(t, memory, `data-bot-changes`)

	skills := renderComponent(t, SkillsAnswer(state.SkillsScreen{BotID: "bot-a"}, state.ChangesScreen{BotID: "bot-a"}, false))
	assert.Contains(t, skills, `data-bot-skills`)
	assert.NotContains(t, skills, `hx-swap-oob`)
	assert.NotContains(t, skills, `data-bot-changes`)
}

// The history on its own (its own tab's answers) is not out of band.
func TestChangesScreenIsNotOutOfBandOnItsOwn(t *testing.T) {
	html := renderComponent(t, Changes(state.ChangesScreen{BotID: "bot-a"}))
	assert.Contains(t, html, `data-bot-changes`)
	assert.NotContains(t, html, `hx-swap-oob`)
}
