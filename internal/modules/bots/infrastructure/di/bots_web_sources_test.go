package di

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// A saved fetch exception applies without any option: the default source is the saved list.
func TestWebSourcesReadTheSavedExceptionsWithoutOptions(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	provider, err := models.NewProvider("p1", "Local", models.KindOpenAI, models.CredentialAPIKey, "http://127.0.0.1:11434/v1", "")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))
	bot, err := models.NewBot("bot1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: t.TempDir(),
	})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, bot))
	saved := persistence.NewWebSettings(handle)
	require.NoError(t, saved.AddFetchException(ctx, "bot1", outbound.FetchException{Host: "wiki.internal.example", Port: 8443}))

	_, exceptions, err := newWebSources(newModuleSettings(nil), saved, nil)
	require.NoError(t, err)
	assert.Equal(t, []outbound.FetchException{{Host: "wiki.internal.example", Port: 8443}}, exceptions.AllowedFor(ctx, "bot1"),
		"without an option the exceptions come from the saved list, read on each call")
}

// The search provider is the static option when one is given, and the saved settings otherwise.
func TestWebSourcesSearchIsTheStaticOptionOrTheSavedSettings(t *testing.T) {
	ctx := context.Background()
	saved := persistence.NewWebSettings(dbtest.New(t))

	search, _, err := newWebSources(newModuleSettings(nil), saved, nil)
	require.NoError(t, err)
	_, err = search.Search(ctx, "go", 3)
	require.ErrorIs(t, err, tools.ErrSearchNotConfigured, "nothing saved and no option: search says so")

	static, _, err := newWebSources(newModuleSettings([]ModuleOption{
		WithSearch(tools.SearchConfig{Provider: tools.SearchSearXNG, BaseURL: "http://127.0.0.1:1"}),
	}), saved, nil)
	require.NoError(t, err)
	_, err = static.Search(ctx, "go", 3)
	require.Error(t, err)
	assert.NotErrorIs(t, err, tools.ErrSearchNotConfigured, "the static option is used, not the empty saved settings")
}

// An unknown static provider is refused at construction, without the credential in the message.
func TestWebSourcesRefusesAnUnknownStaticProviderWithoutTheKey(t *testing.T) {
	_, _, err := newWebSources(newModuleSettings([]ModuleOption{
		WithSearch(tools.SearchConfig{Provider: "bing", APIKey: "k-SECRET"}),
	}), persistence.NewWebSettings(dbtest.New(t)), nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
	assert.NotErrorIs(t, err, berrors.ErrInvalidProvider, "a search configuration error is not a provider error")
}
