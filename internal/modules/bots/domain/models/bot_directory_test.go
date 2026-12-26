package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// newDirectoryBot builds a bot whose directory is /work/bot, saved or not.
func newDirectoryBot(t *testing.T) models.Bot {
	t.Helper()
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work/bot",
	})
	require.NoError(t, err)
	return bot
}

// TestBotCarriesTheRealPathItsDirectoryWasSavedWith: a new bot has no record; the record is the real path of the directory
// the bot was saved with, and it is kept as given.
func TestBotCarriesTheRealPathItsDirectoryWasSavedWith(t *testing.T) {
	bot := newDirectoryBot(t)
	assert.Empty(t, bot.RealWorkdir(), "a bot has no record until it is saved")

	pinned, err := bot.WithRealWorkdir("/srv/bot")
	require.NoError(t, err)

	assert.Equal(t, "/srv/bot", pinned.RealWorkdir())
	assert.Equal(t, "/work/bot", pinned.Workdir(), "the configured directory is unchanged")
	assert.Empty(t, bot.RealWorkdir(), "the original value is not modified")
}

// TestRealWorkdirRecordIsAbsoluteAndClean: a record that is not an absolute clean path is refused; an empty record means none.
func TestRealWorkdirRecordIsAbsoluteAndClean(t *testing.T) {
	bot := newDirectoryBot(t)
	for _, real := range []string{"relative/bot", "/srv/../bot", "/srv/bot/", "/srv//bot"} {
		_, err := bot.WithRealWorkdir(real)
		assert.Error(t, err, real)
	}
	cleared, err := bot.WithRealWorkdir("")
	require.NoError(t, err)
	assert.Empty(t, cleared.RealWorkdir())
}
