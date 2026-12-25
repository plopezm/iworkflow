package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

func newProvider(t *testing.T, id string, kind models.ProviderKind, key string) models.Provider {
	t.Helper()
	credential := models.CredentialToken
	if kind == models.KindAnthropic {
		credential = models.CredentialAPIKey // an Anthropic subscription token is retired
	}
	provider, err := models.NewProvider(id, "Prov "+id, kind, credential, "https://api.example.com/v1", key)
	require.NoError(t, err)
	return provider
}

func newBot(t *testing.T, id string, chat models.ModelRef, embedding models.ModelRef) models.Bot {
	t.Helper()
	bot, err := models.NewBot(id, models.BotSpec{
		Name: "Bot " + id, SystemPrompt: "watch things", Chat: chat, Embedding: embedding, Effort: models.EffortHigh,
		Workdir: "/work/" + id, Toolsets: []models.Toolset{models.ToolNotify, models.ToolMemory}, Paused: true,
	})
	require.NoError(t, err)
	return bot
}

func TestProviderRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	provider := newProvider(t, "p1", models.KindOpenAI, "sk-1")
	require.NoError(t, repo.SaveProvider(ctx, provider))

	got, err := repo.GetProvider(ctx, "p1")
	require.NoError(t, err)
	assert.Equal(t, provider, got)
	assert.Equal(t, models.CredentialToken, got.Credential(), "the credential kind survives the round trip")

	renamed, err := models.NewProvider("p1", "Renamed", models.KindOpenAI, models.CredentialAPIKey, "http://localhost:11434/v1", "")
	require.NoError(t, err)
	require.NoError(t, repo.UpdateProvider(ctx, renamed))
	list, err := repo.ListProviders(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "Renamed", list[0].Name())
	assert.False(t, list[0].HasSecret())
	assert.Equal(t, models.CredentialAPIKey, list[0].Credential())

	assert.ErrorIs(t, repo.UpdateProvider(ctx, newProvider(t, "nope", models.KindOpenAI, "")), berrors.ErrProviderNotFound)
	_, err = repo.GetProvider(ctx, "nope")
	assert.ErrorIs(t, err, berrors.ErrProviderNotFound)
	assert.ErrorIs(t, repo.DeleteProvider(ctx, "nope"), berrors.ErrProviderNotFound)
	require.NoError(t, repo.DeleteProvider(ctx, "p1"))
}

// storedAs returns the bot as the repository stores it: saving records the real path of its directory. The directories of these
// tests do not exist, so the record is the configured path.
func storedAs(t *testing.T, bot models.Bot) models.Bot {
	t.Helper()
	recorded, err := bot.WithRealWorkdir(bot.Workdir())
	require.NoError(t, err)
	return recorded
}

func TestBotRoundTripAndProviderRestrict(t *testing.T) {
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "chat", models.KindAnthropic, "k")))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "emb", models.KindOpenAI, "")))
	chat := models.ModelRef{ProviderID: "chat", Model: "claude"}
	emb := models.ModelRef{ProviderID: "emb", Model: "embed"}

	bot := newBot(t, "b1", chat, emb)
	require.NoError(t, repo.SaveBot(ctx, bot))
	got, err := repo.GetBot(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, storedAs(t, bot), got, "toolsets, effort, workdir, paused flag and both models survive the round trip")
	assert.Equal(t, "/work/b1", got.Workdir())
	assert.Equal(t, models.EffortHigh, got.Effort())

	plain := newBot(t, "b2", chat, models.ModelRef{})
	require.NoError(t, repo.SaveBot(ctx, plain))
	got, err = repo.GetBot(ctx, "b2")
	require.NoError(t, err)
	assert.True(t, got.Embedding().IsZero(), "a bot without embeddings stores no provider")

	assert.ErrorIs(t, repo.DeleteProvider(ctx, "chat"), berrors.ErrProviderInUse)
	assert.ErrorIs(t, repo.DeleteProvider(ctx, "emb"), berrors.ErrProviderInUse)
	still, err := repo.GetProvider(ctx, "chat")
	require.NoError(t, err)
	assert.Equal(t, "chat", still.ID(), "a refused delete leaves the provider stored")

	require.NoError(t, repo.DeleteBot(ctx, "b1"))
	require.NoError(t, repo.DeleteBot(ctx, "b2"))
	assert.ErrorIs(t, repo.DeleteBot(ctx, "b2"), berrors.ErrBotNotFound)
	assert.NoError(t, repo.DeleteProvider(ctx, "chat"))
}

func TestBotRejectsMissingProviderWithoutStoring(t *testing.T) {
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	ghost := newBot(t, "b1", models.ModelRef{ProviderID: "ghost", Model: "m"}, models.ModelRef{})
	assert.ErrorIs(t, repo.SaveBot(ctx, ghost), berrors.ErrProviderNotFound)
	bots, err := repo.ListBots(ctx)
	require.NoError(t, err)
	assert.Empty(t, bots)

	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "real", models.KindAnthropic, "")))
	stored := newBot(t, "b2", models.ModelRef{ProviderID: "real", Model: "m"}, models.ModelRef{})
	require.NoError(t, repo.SaveBot(ctx, stored))
	moved := newBot(t, "b2", models.ModelRef{ProviderID: "ghost", Model: "m"}, models.ModelRef{})
	assert.ErrorIs(t, repo.UpdateBot(ctx, moved), berrors.ErrProviderNotFound)
	got, err := repo.GetBot(ctx, "b2")
	require.NoError(t, err)
	assert.Equal(t, storedAs(t, stored), got, "a refused update leaves the bot as stored")
}

func TestListBotsOrderedByNameAndUpdate(t *testing.T) {
	ctx := context.Background()
	repo := persistence.NewRepository(dbtest.New(t))
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p", models.KindAnthropic, "")))
	chat := models.ModelRef{ProviderID: "p", Model: "m"}
	for _, id := range []string{"z", "a", "m"} {
		require.NoError(t, repo.SaveBot(ctx, newBot(t, id, chat, models.ModelRef{})))
	}
	list, err := repo.ListBots(ctx)
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, []string{"a", "m", "z"}, []string{list[0].ID(), list[1].ID(), list[2].ID()})

	edited, err := models.NewBot("m", models.BotSpec{Name: "Edited", SystemPrompt: "new prompt", Chat: chat, Workdir: "/work/edited"})
	require.NoError(t, err)
	require.NoError(t, repo.UpdateBot(ctx, edited))
	got, err := repo.GetBot(ctx, "m")
	require.NoError(t, err)
	assert.Equal(t, storedAs(t, edited), got)
	assert.ErrorIs(t, repo.UpdateBot(ctx, newBot(t, "none", chat, models.ModelRef{})), berrors.ErrBotNotFound)
}
