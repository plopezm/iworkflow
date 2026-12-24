package bots_test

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

// A fetch exception port outside 0-65535 is refused with a domain error and nothing is stored. Port 0 stays valid: it means
// any port of the host.
func TestFetchExceptionPortOutsideTheRangeIsRefusedAndStoresNothing(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	web := persistence.NewWebSettings(handle)
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p1", models.KindOpenAI, "k")))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "bot1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))

	for _, port := range []int{-1, 65536, 70000} {
		err := web.AddFetchException(ctx, "bot1", outbound.FetchException{Host: "api.internal.example", Port: port})
		require.ErrorIs(t, err, berrors.ErrInvalidFetchException, "port %d is refused", port)
	}
	assert.Empty(t, web.AllowedFor(ctx, "bot1"), "a refused port persists nothing")

	require.NoError(t, web.AddFetchException(ctx, "bot1", outbound.FetchException{Host: "api.internal.example", Port: 65535}))
	require.NoError(t, web.AddFetchException(ctx, "bot1", outbound.FetchException{Host: "wiki.example", Port: 0}), "0 is any port")
	assert.Len(t, web.AllowedFor(ctx, "bot1"), 2)
}

// The web search reads the saved provider on every search: with nothing saved it says so, a saved provider is used, and a
// change made in the settings applies to the next search, with no restart.
func TestStoredSearchUsesTheSavedProviderAndAppliesChanges(t *testing.T) {
	ctx := context.Background()
	first := make(chan searchSeen, 1)
	second := make(chan searchSeen, 1)
	firstSrv := webServer(t, recordSearch(t, first, `{"query":"go","results":[{"title":"One","url":"https://one.example/","content":"first"}]}`))
	secondSrv := webServer(t, recordSearch(t, second, `{"query":"go","results":[{"title":"Two","url":"https://two.example/","content":"second"}]}`))
	web := persistence.NewWebSettings(dbtest.New(t))
	search := tools.NewStoredSearch(web)

	_, err := search.Search(ctx, "go", 3)
	require.ErrorIs(t, err, tools.ErrSearchNotConfigured, "nothing saved: the search says so")

	require.NoError(t, web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: tools.SearchSearXNG, BaseURL: firstSrv.URL}))
	results, err := search.Search(ctx, "go", 3)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "https://one.example/", results[0].URL)
	assert.Equal(t, "/search", (<-first).path, "the saved provider serves the search")

	require.NoError(t, web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: tools.SearchSearXNG, BaseURL: secondSrv.URL}))
	results, err = search.Search(ctx, "go", 3)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "https://two.example/", results[0].URL, "the change applies to the next search")
	assert.Equal(t, "/search", (<-second).path)

	require.NoError(t, web.DeleteSearchSettings(ctx))
	_, err = search.Search(ctx, "go", 3)
	require.ErrorIs(t, err, tools.ErrSearchNotConfigured, "turning search off says so again")
}
