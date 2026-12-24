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

// storedEndpoint is the base URL of the provider p1 that the update tests edit.
const storedEndpoint = "http://127.0.0.1:11434/v1"

// updateForm is the form that edits p1: it keeps every field but the ones over sets.
func updateForm(over url.Values) url.Values {
	form := url.Values{
		"id": {"p1"}, "name": {"Local"}, "kind": {"openai"}, "credential": {"api_key"}, "base_url": {storedEndpoint},
	}
	for k, v := range over {
		form[k] = v
	}
	return form
}

func storedProvider(t *testing.T, f providerFixture, id string) models.Provider {
	t.Helper()
	provider, err := f.repo.GetProvider(context.Background(), id)
	require.NoError(t, err)
	return provider
}

// checkboxOf returns the input element named name, so a test can read its attributes.
func checkboxOf(t *testing.T, body string, name string) string {
	t.Helper()
	at := strings.Index(body, `name="`+name+`"`)
	require.GreaterOrEqual(t, at, 0, "the checkbox %s is rendered", name)
	start := strings.LastIndex(body[:at], "<input")
	require.GreaterOrEqual(t, start, 0)
	end := strings.Index(body[at:], ">")
	require.GreaterOrEqual(t, end, 0)
	return body[start : at+end]
}

// A stored key goes only to the endpoint it was saved for: an update that changes the scheme, host or port without a
// new key, or without asking to remove the key, is refused and changes nothing.
func TestChangingTheEndpointWithoutANewKeyIsRefused(t *testing.T) {
	for name, base := range map[string]string{
		"other host":   "https://attacker.example/v1",
		"other port":   "http://127.0.0.1:11435/v1",
		"other scheme": "https://127.0.0.1:11434/v1",
	} {
		t.Run(name, func(t *testing.T) {
			f := newProviderFixture(t)
			saveKey(t, f, "p1", typedSecret)

			rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"base_url": {base}}))
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), "base URL changed", "the refusal says why")
			assert.NotContains(t, rec.Body.String(), typedSecret, "the refusal never echoes the key")

			stored := storedProvider(t, f, "p1")
			assert.Equal(t, storedEndpoint, stored.BaseURL(), "a refused update changes nothing")
			assert.Equal(t, typedSecret, stored.Secret(), "the stored key is kept, and not sent to the new endpoint")
		})
	}
}

func TestChangingTheEndpointWithANewKeyOrClearingTheStoredOneIsAccepted(t *testing.T) {
	const other = "https://other.example/v1"
	t.Run("new key", func(t *testing.T) {
		f := newProviderFixture(t)
		saveKey(t, f, "p1", typedSecret)
		rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"base_url": {other}, "secret": {"sk-NEW-KEY"}}))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "Provider saved.")
		stored := storedProvider(t, f, "p1")
		assert.Equal(t, other, stored.BaseURL())
		assert.Equal(t, "sk-NEW-KEY", stored.Secret(), "the key typed for the new endpoint is the one stored")
	})
	t.Run("clear stored key", func(t *testing.T) {
		f := newProviderFixture(t)
		saveKey(t, f, "p1", typedSecret)
		rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"base_url": {other}, "clear_secret": {"1"}}))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "Provider saved.")
		stored := storedProvider(t, f, "p1")
		assert.Equal(t, other, stored.BaseURL())
		assert.Empty(t, stored.Secret(), "the stored key is removed, so nothing reaches the new endpoint")
	})
}

// The same endpoint keeps the key: case of the scheme and host, a trailing slash, a different path and a default port
// are the same scheme, host and port.
func TestSameEndpointKeepsTheStoredKey(t *testing.T) {
	for name, base := range map[string]string{
		"case and trailing slash": "HTTP://127.0.0.1:11434/v1/",
		"other path":              "http://127.0.0.1:11434/other",
	} {
		t.Run(name, func(t *testing.T) {
			f := newProviderFixture(t)
			saveKey(t, f, "p1", typedSecret)
			rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"base_url": {base}}))
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), "Provider saved.")
			assert.Equal(t, typedSecret, storedProvider(t, f, "p1").Secret(), "the stored key is kept")
		})
	}
}

func TestDefaultPortIsTheSameEndpointAsTheSchemeDefault(t *testing.T) {
	f := newProviderFixture(t)
	provider, err := models.NewProvider("p1", "Cloud", models.KindOpenAI, models.CredentialAPIKey, "https://api.example.com/v1", typedSecret)
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(context.Background(), provider))

	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"id": {"p1"}, "name": {"Cloud"}, "kind": {"openai"}, "credential": {"api_key"}, "base_url": {"https://api.example.com:443/v1"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")
	assert.Equal(t, typedSecret, storedProvider(t, f, "p1").Secret(), ":443 is the https default, so the key is kept")
}

// A refused update keeps the "clear stored key" box as the user left it, so a second save does not undo the choice.
func TestRefusedUpdateKeepsTheClearStoredKeyBoxChecked(t *testing.T) {
	t.Run("box was checked", func(t *testing.T) {
		f := newProviderFixture(t)
		saveKey(t, f, "p1", typedSecret)
		rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"name": {""}, "clear_secret": {"1"}}))
		require.Equal(t, http.StatusOK, rec.Code)
		body := rec.Body.String()
		assert.Contains(t, body, "the name is required", "the refusal is shown")
		assert.Contains(t, checkboxOf(t, body, "clear_secret"), " checked", "the refused form still asks to remove the key")
		assert.NotContains(t, body, typedSecret, "the refused form never echoes the key")
		assert.Equal(t, typedSecret, storedProvider(t, f, "p1").Secret(), "a refused save removes nothing")
	})
	t.Run("box was not checked", func(t *testing.T) {
		f := newProviderFixture(t)
		saveKey(t, f, "p1", typedSecret)
		rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"name": {""}}))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.NotContains(t, checkboxOf(t, rec.Body.String(), "clear_secret"), " checked")
	})
}
