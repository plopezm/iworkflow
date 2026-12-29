package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The providers screen lists an Anthropic provider with its key state, and a claude-code provider without any key badge.
func TestProvidersPageShowsAnthropicAndClaudeCodeProviders(t *testing.T) {
	f := newProviderFixture(t)
	ctx := context.Background()
	anthropic, err := models.NewProvider("a1", "Claude API", models.KindAnthropic, models.CredentialAPIKey, "", "sk-ant-STORED")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(ctx, anthropic))
	login, err := models.NewProvider("c1", "Login", models.KindClaudeCode, "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(ctx, login))

	page := renderPage(t, f)
	assert.Contains(t, page, "Anthropic API", "the Anthropic kind is labelled")
	assert.Contains(t, page, "https://api.anthropic.com", "an Anthropic provider shows the default URL")
	assert.Contains(t, page, "Claude Code on this machine", "the claude-code kind is labelled")
	assert.NotContains(t, page, "sk-ant-STORED", "the stored Anthropic key never reaches the page")
	assert.Equal(t, 1, strings.Count(page, ">Key stored</span>"), "only the Anthropic provider has a key badge")
	assert.Equal(t, 0, strings.Count(page, ">No key</span>"), "the claude-code provider shows no key badge at all")
}

// A claude-code provider stores no key and no URL: the form may give a URL, which is dropped.
func TestSaveClaudeCodeProviderStoresNoKeyAndNoURL(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Login"}, "kind": {"claude-code"}, "base_url": {"https://ignored.example/v1"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	require.Len(t, providers, 1)
	assert.Equal(t, models.KindClaudeCode, providers[0].Kind())
	assert.Equal(t, models.CredentialNone, providers[0].Credential())
	assert.Empty(t, providers[0].BaseURL(), "a claude-code provider keeps no base URL")
	assert.False(t, providers[0].HasSecret())
}

// A key typed for a claude-code provider is discarded, not refused: the field is hidden for the kind, so the user cannot clear it.
// The key is never stored or echoed, and the provider saves without it.
func TestClaudeCodeProviderDiscardsATypedKey(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Login"}, "kind": {"claude-code"}, "secret": {typedSecret},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")
	assert.NotContains(t, rec.Body.String(), typedSecret, "the typed key is never echoed")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	require.Len(t, providers, 1)
	assert.False(t, providers[0].HasSecret(), "the typed key is never stored")
	assert.Empty(t, providers[0].Secret(), "the typed key is never kept in memory of the provider either")
	assert.Equal(t, models.CredentialNone, providers[0].Credential())
}

// An Anthropic provider with no URL gets the public API URL, and its key is stored.
func TestSaveAnthropicProviderDefaultsItsBaseURL(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Claude API"}, "kind": {"anthropic"}, "credential": {"api_key"}, "secret": {typedSecret},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	require.Len(t, providers, 1)
	assert.Equal(t, models.DefaultAnthropicURL, providers[0].BaseURL())
	assert.Equal(t, typedSecret, providers[0].Secret())
}

// Anthropic takes an API key only: a subscription token is refused with the way to use a login instead.
func TestAnthropicSubscriptionTokenIsRefused(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Claude"}, "kind": {"anthropic"}, "credential": {"token"}, "secret": {typedSecret},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "take an API key")
	assert.NotContains(t, rec.Body.String(), typedSecret)

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	assert.Empty(t, providers)
}

// Switching a stored provider to claude-code drops its key: the claude CLI keeps the login, and no key is left behind.
// The stored endpoint is not a reason to refuse it, because a claude-code provider has none.
func TestSwitchingToClaudeCodeDropsTheStoredKey(t *testing.T) {
	f := newProviderFixture(t)
	saveKey(t, f, "p1", typedSecret)

	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"id": {"p1"}, "name": {"Login"}, "kind": {"claude-code"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")

	stored := storedProvider(t, f, "p1")
	assert.Equal(t, models.KindClaudeCode, stored.Kind())
	assert.False(t, stored.HasSecret(), "the stored key is dropped")
	assert.Empty(t, stored.BaseURL())
}

// A token chosen for a claude-code provider is refused through the screen, and nothing is stored: the provider is not saved
// without the credential the user picked.
func TestClaudeCodeProviderRefusesAChosenToken(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Login"}, "kind": {"claude-code"}, "credential": {"token"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "credential kind", "the refusal says why")
	assert.NotContains(t, rec.Body.String(), "Provider saved.")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	assert.Empty(t, providers, "a refused save stores nothing")
}

// PRESERVE: the default key the editor sends for a claude-code provider is dropped, and the provider saves as before.
func TestClaudeCodeProviderSavesWithTheDefaultKeyKind(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Login"}, "kind": {"claude-code"}, "credential": {"api_key"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	require.Len(t, providers, 1)
	assert.Equal(t, models.CredentialNone, providers[0].Credential())
}

// A stored provider with a token that is changed to claude-code keeps its token when the save names the token: a claude-code
// provider has no credential kind, so the choice is refused, as on create, and nothing changes. The default key kind is
// dropped, so switching the same provider with the default saves it and drops the token.
func TestSwitchingAStoredTokenProviderToClaudeCodeIsRefusedUntilTheCredentialChanges(t *testing.T) {
	f := newProviderFixture(t)
	ctx := context.Background()
	token, err := models.NewProvider("p1", "Remote", models.KindOpenAI, models.CredentialToken, "https://api.example.com/v1", "tok-stored")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(ctx, token))

	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"id": {"p1"}, "name": {"Remote"}, "kind": {"claude-code"}, "credential": {"token"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "credential kind", "the refusal says why the token stays")
	assert.NotContains(t, rec.Body.String(), "Provider saved.")
	kept := storedProvider(t, f, "p1")
	assert.Equal(t, models.KindOpenAI, kept.Kind(), "the refused switch changes nothing")
	assert.Equal(t, models.CredentialToken, kept.Credential())
	assert.True(t, kept.HasSecret(), "the stored token is kept")

	rec = f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"id": {"p1"}, "name": {"Remote"}, "kind": {"claude-code"}, "credential": {"api_key"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.", "with the default credential the switch saves")
	switched := storedProvider(t, f, "p1")
	assert.Equal(t, models.KindClaudeCode, switched.Kind())
	assert.False(t, switched.HasSecret(), "the stored token is dropped")
}

// TestClaudeCodeRowShowsItsCLISession: a claude-code row shows the session of its CLI (S2). The fake CLI of the fixture is
// signed in, so the row says so and offers no sign-in.
func TestClaudeCodeRowShowsItsCLISession(t *testing.T) {
	f := newProviderFixture(t)
	login, err := models.NewProvider("c2", "Session row", models.KindClaudeCode, "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(context.Background(), login))

	page := renderPage(t, f)
	assert.Contains(t, page, "CLI session", "the row names the session")
	assert.Contains(t, page, "Signed in", "a signed-in CLI shows as connected")
	assert.NotContains(t, page, "/bots/providers/c2/session/login", "a signed-in CLI offers no sign-in")
}
