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
