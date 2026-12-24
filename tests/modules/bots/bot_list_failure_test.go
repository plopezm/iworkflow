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

// corruptBotList stores a toolsets value that cannot be decoded in one bot: the list of every bot cannot be read, while the
// page of the other bot still can.
func corruptBotList(t *testing.T, env screenEnv, id string) {
	t.Helper()
	_, err := env.db.ExecContext(context.Background(), "UPDATE bots SET toolsets = 'not json' WHERE id = ?", id)
	require.NoError(t, err)
}

// A change on a bot's page answers with the list's rows refreshed, so the list the dock keeps is not stale. When the list cannot
// be read, that refresh must not go out: it would replace the list with an empty one.
func TestSaveOfABotKeepsTheListWhenTheListCannotBeRead(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	env.addBot(t, "b2", "Beta", "/srv/beta", false)
	corruptBotList(t, env, "b2")

	rec := env.do(t, http.MethodPost, state.BotSaveURL("b1"), url.Values{
		"name": {"Renamed"}, "chat_provider": {"p1"}, "chat_model": {"qwen"}, "workdir": {"/srv/renamed"}, "status": {"active"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Bot saved.")
	stored, err := env.repo.GetBot(context.Background(), "b1")
	require.NoError(t, err)
	assert.Equal(t, "Renamed", stored.Name(), "the change itself is stored")
	assert.NotContains(t, rec.Body.String(), state.BotsRowsID, "an unreadable list must not be sent out of band as an empty list")
}

func TestDeleteOfABotKeepsTheListWhenTheListCannotBeRead(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	env.addBot(t, "b2", "Beta", "/srv/beta", false)
	corruptBotList(t, env, "b2")

	rec := env.do(t, http.MethodPost, state.BotDeleteURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Bot deleted.")
	assert.NotContains(t, rec.Body.String(), state.BotsRowsID, "an unreadable list must not be sent out of band as an empty list")
}

// PRESERVE: when the list can be read, a change on the page still refreshes the list's rows.
func TestSaveOfABotRefreshesTheListWhenItCanBeRead(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSaveURL("b1"), url.Values{
		"name": {"Renamed"}, "chat_provider": {"p1"}, "chat_model": {"qwen"}, "workdir": {"/srv/renamed"}, "status": {"active"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), state.BotsRowsID)
	assert.Contains(t, rec.Body.String(), "Renamed", "the refreshed list shows the new name")
}
