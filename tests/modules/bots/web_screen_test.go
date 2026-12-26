package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// The key typed on the web search screen goes to the store and nowhere else: no page, no answer and no error shows it.
const webTypedKey = "tvly-typed-key-0000"

func TestWebSearchScreenNeverShowsTheKey(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()

	rec := env.do(t, http.MethodPost, "/bots/web/save", url.Values{
		"provider": {"tavily"}, "base_url": {"https://api.tavily.example/v1"}, "api_key": {webTypedKey},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Web search saved.")
	assert.NotContains(t, rec.Body.String(), webTypedKey, "the answer to the save does not show the key")
	assert.Contains(t, rec.Body.String(), "A key is stored.", "the screen says that a key is stored")

	page := env.render(t, env.handlers.WebPage(ctx))
	assert.NotContains(t, page, webTypedKey, "the page does not show the key")
	assert.Contains(t, page, `name="api_key"`)
	assert.NotContains(t, page, `name="api_key" class="input" autocomplete="new-password" value="tvly`, "the key field starts empty")

	stored, found, err := env.web.GetSearchSettings(ctx)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, webTypedKey, stored.APIKey, "the key is stored")
}

// Saving the other fields keeps the stored key; changing the address refuses the save and keeps the typed form.
func TestChangingTheSearchAddressRefusesTheStoredKey(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	require.Equal(t, http.StatusOK, env.do(t, http.MethodPost, "/bots/web/save", url.Values{
		"provider": {"tavily"}, "base_url": {"https://api.tavily.example/v1"}, "api_key": {webTypedKey},
	}).Code)

	rec := env.do(t, http.MethodPost, "/bots/web/save", url.Values{
		"provider": {"tavily"}, "base_url": {"https://attacker.example/v1"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "would be sent to another endpoint")
	assert.Contains(t, rec.Body.String(), `value="https://attacker.example/v1"`, "the typed address stays in the form")
	assert.NotContains(t, rec.Body.String(), webTypedKey)

	stored, _, err := env.web.GetSearchSettings(ctx)
	require.NoError(t, err)
	assert.Equal(t, "https://api.tavily.example/v1", stored.BaseURL, "the stored address did not change")
	assert.Equal(t, webTypedKey, stored.APIKey, "the stored key did not move")
}

// The form is the screen's own: a save from another site never reaches the handler.
func TestCrossSiteWebSaveIsRefused(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/web/save", url.Values{
		"provider": {"exa"}, "api_key": {webTypedKey},
	}, "Origin", "https://attacker.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	_, found, err := env.web.GetSearchSettings(context.Background())
	require.NoError(t, err)
	assert.False(t, found, "nothing was stored")
}

// Turning web search off removes the configuration, the key with it.
func TestTurningWebSearchOffRemovesTheKey(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	require.NoError(t, env.web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "exa", APIKey: webTypedKey}))

	rec := env.do(t, http.MethodPost, "/bots/web/delete", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Web search is off.")
	_, found, err := env.web.GetSearchSettings(ctx)
	require.NoError(t, err)
	assert.False(t, found)
}

// An unknown provider is refused and says so; nothing is stored.
func TestUnknownSearchProviderIsRefused(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/web/save", url.Values{"provider": {"google"}, "api_key": {webTypedKey}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "unknown provider")
	_, found, err := env.web.GetSearchSettings(context.Background())
	require.NoError(t, err)
	assert.False(t, found)
}

// The route of the managed instance answers only its own content: the form is not rendered again by the refresh.
func TestWebStatusRouteAnswersOnlyTheInstance(t *testing.T) {
	env := screenSetup(t)
	env.search.status = outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: "http://127.0.0.1:4100"}

	rec := env.do(t, http.MethodGet, "/bots/web/status", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "running at http://127.0.0.1:4100")
	assert.Contains(t, body, `data-web-phase="running"`)
	assert.NotContains(t, body, "<section", "the refresh answers the instance, not the screen")
	assert.NotContains(t, body, "<form")
	assert.NotContains(t, body, "api_key")
}

// Each phase of the managed instance is said in words on the route the tab refreshes.
func TestWebStatusRouteShowsEachPhase(t *testing.T) {
	cases := []struct {
		status outbound.LocalSearchStatus
		want   string
	}{
		{outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, "not running"},
		{outbound.LocalSearchStatus{Phase: outbound.LocalSearchDisabled}, "IWF_SEARXNG"},
		{outbound.LocalSearchStatus{Phase: outbound.LocalSearchInstalling}, "installing"},
		{outbound.LocalSearchStatus{Phase: outbound.LocalSearchStarting}, "starting"},
		{outbound.LocalSearchStatus{Phase: outbound.LocalSearchFailed, Detail: "no network"}, "failed: no network"},
	}
	for _, tc := range cases {
		env := screenSetup(t)
		env.search.status = tc.status
		rec := env.do(t, http.MethodGet, "/bots/web/status", nil)
		require.Equal(t, http.StatusOK, rec.Code, "phase %s", tc.status.Phase)
		assert.Contains(t, rec.Body.String(), tc.want, "phase %s", tc.status.Phase)
	}
}

// With the managed instance on, Turn off returns to the automatic search: the provider goes, the instance does not stop
// being offered, and the notice says so.
func TestTurningWebSearchOffReturnsToTheAutomaticSearch(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	env.search.status = outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: "http://127.0.0.1:4100"}
	require.NoError(t, env.web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "exa", APIKey: webTypedKey}))

	rec := env.do(t, http.MethodPost, "/bots/web/delete", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Back to the automatic local search.")
	assert.NotContains(t, rec.Body.String(), "Web search is off.")
	_, found, err := env.web.GetSearchSettings(ctx)
	require.NoError(t, err)
	assert.False(t, found, "the provider and its key are removed")

	page := env.render(t, env.handlers.WebPage(ctx))
	assert.Contains(t, page, "Automatic:")
	assert.NotContains(t, page, webTypedKey, "the key is not shown")
}

// A saved provider takes precedence, and the screen says the managed instance is not used; with it off there is nothing to say.
func TestSavedProviderSaysTheManagedInstanceIsNotUsed(t *testing.T) {
	const note = "is not used while a provider is saved"
	ctx := context.Background()

	env := screenSetup(t)
	env.search.status = outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: "http://127.0.0.1:4100"}
	require.NoError(t, env.web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "brave", APIKey: webTypedKey}))
	assert.Contains(t, env.render(t, env.handlers.WebPage(ctx)), note)

	off := screenSetup(t)
	require.NoError(t, off.web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "brave", APIKey: webTypedKey}))
	assert.NotContains(t, off.render(t, off.handlers.WebPage(ctx)), note)
}
