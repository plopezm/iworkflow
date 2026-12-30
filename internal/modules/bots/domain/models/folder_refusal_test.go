package models_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// A refused folder is an invalid bot, with its reason as a code. The log text stays the one it always had.
func TestCheckBotFolderRefusalKeepsItsTextAndItsReason(t *testing.T) {
	err := models.CheckBotFolder("/data/app/bot", "/data/app")

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrInvalidBot)
	assert.EqualError(t, err, "invalid bot: the bot's directory /data/app/bot is inside the app data folder")
	var refusal models.FolderRefusal
	require.True(t, errors.As(err, &refusal))
	assert.Equal(t, models.FolderInsideData, refusal.Reason)
	assert.Equal(t, "/data/app/bot", refusal.Path)
}

func TestCheckBotFolderRefusesAFolderThatContainsTheDataFolder(t *testing.T) {
	err := models.CheckBotFolder("/data", "/data/app")

	var refusal models.FolderRefusal
	require.True(t, errors.As(err, &refusal))
	assert.Equal(t, models.FolderContainsData, refusal.Reason)
	assert.EqualError(t, err, "invalid bot: the bot's directory /data contains the app data folder")
}

func TestCheckBotFolderWithoutADataFolderSaysItIsUnknown(t *testing.T) {
	err := models.CheckBotFolder("/work", "")

	var refusal models.FolderRefusal
	require.True(t, errors.As(err, &refusal))
	assert.Equal(t, models.FolderUnknownData, refusal.Reason)
	assert.EqualError(t, err, "invalid bot: the data folder is unknown")
}
