package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The settings tab of a bot (S8) is the bot form open, with the stored values, and the network exceptions and the deletion
// cards under it. A saved edit keeps the form open with what was stored, so the tab never falls back to a summary.

func TestSettingsTabOpensTheBotFormWithItsStoredValues(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	page := env.render(t, env.handlers.BotTabPage(context.Background(), "b1", state.BotTabSettings, ""))
	assert.Contains(t, page, `data-bot-editor`, "the form is open on the settings tab")
	assert.Contains(t, page, `value="Alpha"`, "the form shows the stored name")
	assert.Contains(t, page, `value="/srv/alpha"`, "the form shows the stored workdir")
	assert.NotContains(t, page, `data-bot-summary`, "the tab does not fall back to a summary")
	assert.Contains(t, page, `data-bot-exceptions`, "the exceptions card is on the tab")
	assert.Contains(t, page, `data-bot-delete`, "the deletion card is on the tab")
}

func TestSavedSettingsKeepTheFormOpenWithWhatWasStored(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSaveURL("b1"), url.Values{
		"name": {"Renamed"}, "chat_provider": {"p1"}, "chat_model": {"qwen"}, "workdir": {"/srv/renamed"}, "status": {"paused"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "Bot saved.", "the save says so")
	assert.Contains(t, body, `data-bot-editor`, "the form stays open after a save")
	assert.Contains(t, body, `value="Renamed"`, "the form shows what was stored")
}
