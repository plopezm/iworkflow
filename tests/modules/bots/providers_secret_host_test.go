package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/state"
)

// A host that folds to a different name must never keep the stored key. "openİ.com" (U+0130) and its percent-encoded
// form are other hosts than "openi.com", and the HTTP client dials them as other hosts, but a lowercase fold maps U+0130
// to "i" and would take them for the stored host. A refused update changes nothing.
func TestNonASCIIHostNeverKeepsTheStoredKey(t *testing.T) {
	for name, base := range map[string]string{
		"dotted capital I":     "https://api.openİ.com/v1",
		"percent-encoded form": "https://api.open%C4%B0.com/v1",
	} {
		t.Run(name, func(t *testing.T) {
			f := newProviderFixture(t)
			ctx := context.Background()
			provider, err := models.NewProvider("p1", "Cloud", models.KindOpenAI, models.CredentialAPIKey, "https://api.openi.com/v1", typedSecret)
			require.NoError(t, err)
			require.NoError(t, f.repo.SaveProvider(ctx, provider))

			rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
				"id": {"p1"}, "name": {"Cloud"}, "kind": {"openai"}, "credential": {"api_key"}, "base_url": {base},
			})
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), "base URL changed", "the change is refused")
			assert.NotContains(t, rec.Body.String(), typedSecret)

			stored := storedProvider(t, f, "p1")
			assert.Equal(t, "https://api.openi.com/v1", stored.BaseURL(), "the stored URL is unchanged")
			assert.Equal(t, typedSecret, stored.Secret(), "the stored key is unchanged")
		})
	}
}

// A key field of only spaces is blank: it keeps the stored key like an empty one, and a changed endpoint with it is refused.
func TestSpacesOnlyKeyFieldKeepsTheStoredKey(t *testing.T) {
	t.Run("same endpoint", func(t *testing.T) {
		f := newProviderFixture(t)
		saveKey(t, f, "p1", typedSecret)
		rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"secret": {"   "}}))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "Provider saved.")
		assert.Equal(t, typedSecret, storedProvider(t, f, "p1").Secret(), "the stored key is kept")
	})
	t.Run("changed endpoint", func(t *testing.T) {
		f := newProviderFixture(t)
		saveKey(t, f, "p1", typedSecret)
		rec := f.do(t, http.MethodPost, state.ProviderSavePath, updateForm(url.Values{"secret": {" \t "}, "base_url": {"https://other.example/v1"}}))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "base URL changed")
		stored := storedProvider(t, f, "p1")
		assert.Equal(t, storedEndpoint, stored.BaseURL())
		assert.Equal(t, typedSecret, stored.Secret())
	})
}
