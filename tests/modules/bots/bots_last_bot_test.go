package bots_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// Deleting the last bot from its page refreshes the list out of band with no rows, so the list must say it is empty: the
// message is part of the refreshed rows, not of the page the answer replaces.
func TestDeleteOfTheLastBotShowsTheEmptyListMessage(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotDeleteURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Bot deleted.")

	body := rec.Body.String()
	at := strings.Index(body, state.BotsRowsID)
	require.GreaterOrEqual(t, at, 0, "the list's rows are refreshed out of band")
	assert.Contains(t, body[at:], "No bots yet.", "the refreshed list with no bots says it is empty")
}
