package di_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// folderModule returns the composed bots module over a fresh database and data folder, with one provider saved, and the
// provider's id.
func folderModule(t *testing.T, dataDir string) (*di.Module, string) {
	t.Helper()
	ctx := context.Background()
	module, err := di.NewModule(dbtest.New(t), dataDir, nil)
	require.NoError(t, err)
	_, err = module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: "http://127.0.0.1:1", Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	return module, providers[0].ID()
}

// botSpecIn is a bot whose directory is dir.
func botSpecIn(provider string, dir string) models.BotSpec {
	return models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: provider, Model: "m"}, Workdir: dir, Toolsets: []models.Toolset{models.ToolFS},
	}
}

// A bot's directory that is or contains the data folder, or lies inside it, is refused when the bot is saved, however it is
// spelled: through a link, or as a path that does not exist yet. Nothing is stored.
func TestBotDirectoryHoldingTheDataFolderIsRefusedOnSave(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	dataDir := filepath.Join(base, "iwf")
	require.NoError(t, os.Mkdir(dataDir, 0o755))
	module, provider := folderModule(t, dataDir)

	link := filepath.Join(base, "link-to-data")
	require.NoError(t, os.Symlink(dataDir, link))
	linkToBase := filepath.Join(base, "link-to-base")
	require.NoError(t, os.Symlink(base, linkToBase))
	dangling := filepath.Join(base, "dangling")
	require.NoError(t, os.Symlink(filepath.Join(dataDir, "missing", "target"), dangling))

	refused := map[string]string{
		"the data folder":                       dataDir,
		"a folder that contains the data":       base,
		"a link to the data folder":             link,
		"a link to a folder holding the data":   linkToBase,
		"a folder inside the data folder":       filepath.Join(dataDir, "bot"),
		"a folder not yet inside the data":      filepath.Join(dataDir, "later", "bot"),
		"a link that leads nowhere in the data": dangling,
	}
	for name, dir := range refused {
		t.Run(name, func(t *testing.T) {
			_, err := module.CreateBot.Execute(ctx, botSpecIn(provider, dir))
			require.ErrorIs(t, err, berrors.ErrInvalidBot)
		})
	}
	stored, err := module.ListBots.Execute(ctx)
	require.NoError(t, err)
	assert.Empty(t, stored, "a refused bot is never stored")
}

// A directory beside the data folder is saved, existing or not; an update to a refused directory keeps the bot's directory.
func TestBotDirectoryBesideTheDataFolderIsSavedAndAnUpdateToADataFolderIsRefused(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	dataDir := filepath.Join(base, "iwf")
	require.NoError(t, os.Mkdir(dataDir, 0o755))
	module, provider := folderModule(t, dataDir)
	existing := filepath.Join(base, "bot-a")
	require.NoError(t, os.Mkdir(existing, 0o755))

	created, err := module.CreateBot.Execute(ctx, botSpecIn(provider, existing))
	require.NoError(t, err)
	_, err = module.CreateBot.Execute(ctx, botSpecIn(provider, filepath.Join(base, "bot-b")))
	require.NoError(t, err, "a directory that does not exist yet, beside the data folder, is saved")

	_, err = module.UpdateBot.Execute(ctx, created.ID(), botSpecIn(provider, dataDir))
	require.ErrorIs(t, err, berrors.ErrInvalidBot)
	kept, err := module.GetBot.Execute(ctx, created.ID())
	require.NoError(t, err)
	assert.Equal(t, existing, kept.Workdir())
}
