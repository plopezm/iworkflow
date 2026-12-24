package bots_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// historyHeader is the request header the page sends when the change history of the bot it changes is open (bots_history.js),
// with that bot's id as its value. Only then does an answer refresh the history out of band: an out-of-band element with no
// target makes htmx log an error.
const historyHeader string = "X-Bots-History-Open"

// historyRefresh is the out-of-band refresh of the history in an answer. The history section carries the attribute.
const historyRefresh string = `data-bot-changes`

// PRESENT: a memory save answers with the history refreshed out of band when the page has the history open.
func TestSaveMemoryRefreshesAnOpenHistoryOutOfBand(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"Lives in Madrid."}}, historyHeader, "b1")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), historyRefresh, "the open history is refreshed")
	assert.Contains(t, rec.Body.String(), `hx-swap-oob="morph"`, "the refresh morphs the open history")
}

// The page without an open history gets no out-of-band element: there is no target for it, and htmx would log an error.
func TestSaveMemoryWithoutAnOpenHistorySendsNoHistoryRefresh(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"Lives in Madrid."}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Memory saved.")
	assert.NotContains(t, rec.Body.String(), historyRefresh, "no history refresh goes out to a page that has no history")
	assert.NotContains(t, rec.Body.String(), `hx-swap-oob`, "no out-of-band element goes out")
}

// PRESENT: a memory delete refreshes an open history the same way.
func TestDeleteMemoryRefreshesAnOpenHistoryOutOfBand(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	require.Equal(t, http.StatusOK, env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"Lives in Madrid."}}).Code)
	memories := memoryOf(t, env)
	require.Len(t, memories, 1)

	rec := env.do(t, http.MethodPost, state.BotMemoryDeleteURL("b1", memories[0].ID()), nil, historyHeader, "b1")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), historyRefresh)
	assert.Contains(t, rec.Body.String(), `hx-swap-oob="morph"`)
}

// PRESENT: a skill save refreshes an open history out of band.
func TestSaveSkillRefreshesAnOpenHistoryOutOfBand(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"name": {"triage"}, "description": {"Triage the inbox"}, "instructions": {"Sort by urgency."},
	}, historyHeader, "b1")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), historyRefresh)
	assert.Contains(t, rec.Body.String(), `hx-swap-oob="morph"`)
}

// The same page without an open history: a skill save sends no history refresh.
func TestSaveSkillWithoutAnOpenHistorySendsNoHistoryRefresh(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"name": {"triage"}, "description": {"Triage the inbox"}, "instructions": {"Sort by urgency."},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Skill saved.")
	assert.False(t, strings.Contains(rec.Body.String(), historyRefresh), "no history refresh goes out to a page that has no history")
}

// The header names the bot the request changes. Another bot's open history gets no refresh: it has no target on this page.
func TestSaveMemoryDoesNotRefreshAnotherBotsHistory(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	env.addBot(t, "b2", "Beta", "/srv/beta", false)

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"Lives in Madrid."}}, historyHeader, "b2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), historyRefresh, "the history of another bot is not refreshed")
	assert.NotContains(t, rec.Body.String(), `hx-swap-oob`)
}
