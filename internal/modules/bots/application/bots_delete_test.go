package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// seedDeletableBot stores one bot "vec" with a memory file in the fake stores.
func seedDeletableBot(t *testing.T) (*fakeRepo, *fakeMemoryStores) {
	t.Helper()
	repo := newFakeRepo()
	bot, err := models.NewBot("vec", models.BotSpec{Name: "Vec", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work"})
	require.NoError(t, err)
	repo.bots[bot.ID()] = bot
	stores := newFakeMemoryStores()
	stores.stores["vec"] = newFakeMemoryStore()
	return repo, stores
}

func TestDeleteBotRemovesTheMemoryFileBeforeTheRow(t *testing.T) {
	repo, stores := seedDeletableBot(t)
	rowAtFileRemoval := false
	stores.onDelete = func(botID string) {
		_, rowAtFileRemoval = repo.bots[botID]
	}

	require.NoError(t, application.NewDeleteBot(repo, stores, nil, nil).Execute(context.Background(), "vec"))
	assert.True(t, rowAtFileRemoval, "the row still exists while the file is removed, so a failed removal keeps the bot")
	assert.Equal(t, []string{"vec"}, stores.deleted)
	assert.Empty(t, repo.bots)
	assert.Empty(t, stores.stores)
}

func TestDeleteBotKeepsTheRowWhenTheFileCannotBeRemoved(t *testing.T) {
	repo, stores := seedDeletableBot(t)
	stores.failDelete = errDisk

	err := application.NewDeleteBot(repo, stores, nil, nil).Execute(context.Background(), "vec")
	assert.ErrorIs(t, err, errDisk)
	assert.Contains(t, repo.bots, "vec", "the bot is not deleted when its memory file is still there")
}

func TestDeleteBotReportsWhenTheRowFailsAfterTheFileIsGone(t *testing.T) {
	repo, stores := seedDeletableBot(t)
	repo.failDeleteBot = errDisk

	err := application.NewDeleteBot(repo, stores, nil, nil).Execute(context.Background(), "vec")
	assert.ErrorIs(t, err, errDisk, "the failing part is reported")
	assert.Equal(t, []string{"vec"}, stores.deleted, "the file went first, so the bot can be deleted again without losing anything")
	assert.Contains(t, repo.bots, "vec")
}

func TestDeleteBotOfUnknownIdTouchesNoFile(t *testing.T) {
	repo, stores := seedDeletableBot(t)

	err := application.NewDeleteBot(repo, stores, nil, nil).Execute(context.Background(), "../vec")
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
	assert.Empty(t, stores.deleted)
	assert.Contains(t, repo.bots, "vec")
}
