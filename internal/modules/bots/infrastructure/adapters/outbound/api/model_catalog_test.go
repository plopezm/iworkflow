package api_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// The model listing of a provider: the endpoint's models with the provider's own auth, the Claude aliases, and the Codex
// catalog of its CLI. A failed listing never carries the secret, and an answer is bounded.

func TestOpenAIListingReadsTheModelsEndpointWithTheKey(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		writeJSON(w, http.StatusOK, `{"object":"list","data":[{"id":"llama3"},{"id":""},{"id":"nomic-embed-text"}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "sk-listing")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	ids, err := catalog.Models(context.Background(), provider)

	require.NoError(t, err)
	assert.Equal(t, []string{"llama3", "nomic-embed-text"}, ids, "blank ids are dropped, the order is the provider's")
	assert.Equal(t, http.MethodGet, gotMethod)
	assert.Equal(t, "/v1/models", gotPath)
	assert.Equal(t, "Bearer sk-listing", gotAuth, "the listing uses the provider's own credential")
}

func TestAnthropicListingSendsTheKeyAndTheVersion(t *testing.T) {
	var gotPath, gotKey, gotVersion string
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotVersion = r.URL.Path, r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		writeJSON(w, http.StatusOK, `{"data":[{"id":"claude-sonnet-5-5"}],"has_more":false}`)
	})
	provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, server.URL, "ak-listing")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	ids, err := catalog.Models(context.Background(), provider)

	require.NoError(t, err)
	assert.Equal(t, []string{"claude-sonnet-5-5"}, ids)
	assert.True(t, strings.HasPrefix(gotPath, "/v1/models"), "the listing asks the models endpoint, got %q", gotPath)
	assert.Equal(t, "ak-listing", gotKey)
	assert.NotEmpty(t, gotVersion, "the Anthropic API needs its version header")
}

func TestListingIsNotFollowedOnARedirectAndNamesNoSecret(t *testing.T) {
	var hits atomic.Int32
	elsewhere := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		writeJSON(w, http.StatusOK, `{"data":[]}`)
	})
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", elsewhere.URL+"/v1/models")
		w.WriteHeader(http.StatusFound)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "sk-redirect")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	_, err := catalog.Models(context.Background(), provider)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "redirect", "the refusal says what happened")
	assert.Zero(t, hits.Load(), "the credential is never sent to the redirect target")
	assert.NotContains(t, err.Error(), "sk-redirect")
}

func TestListingFailureNeverShowsTheSecret(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusUnauthorized, `{"error":"bad key sk-echoed"}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "sk-echoed")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	_, err := catalog.Models(context.Background(), provider)

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "sk-echoed", "the provider's echo of the key is scrubbed")
}

func TestListingAnswerIsBounded(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[],"pad":"`+strings.Repeat("x", api.MaxListBytes)+`"}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	_, err := catalog.Models(context.Background(), provider)

	require.Error(t, err, "an answer over the listing cap is refused, not read whole")
	assert.Contains(t, err.Error(), "larger")
}

func TestSuccessfulListingIsCachedForAWhile(t *testing.T) {
	var calls atomic.Int32
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeJSON(w, http.StatusOK, `{"data":[{"id":"llama3"}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	for range 3 {
		ids, err := catalog.Models(context.Background(), provider)
		require.NoError(t, err)
		assert.Equal(t, []string{"llama3"}, ids)
	}
	assert.Equal(t, int32(1), calls.Load(), "the form asks the provider once, not on every render")
}

func TestClaudeCodeListsTheAliasesWithoutAnyCall(t *testing.T) {
	provider := newProvider(t, models.KindClaudeCode, models.CredentialNone, "", "")
	catalog := api.NewModelCatalog(api.NewTransport(nil, nil), "")

	ids, err := catalog.Models(context.Background(), provider)

	require.NoError(t, err)
	assert.Equal(t, []string{"fable", "opus", "sonnet", "haiku"}, ids)
}

func TestCodexListsTheListedModelsOfItsCatalog(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake codex is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "codex")
	script := "#!/bin/sh\ncat <<'EOF'\n" +
		`{"models":[{"slug":"gpt-listed","visibility":"list"},{"slug":"gpt-internal","visibility":"hide"},{"slug":"gpt-second","visibility":"list"}]}` +
		"\nEOF\n"
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755))
	provider := newProvider(t, models.KindCodex, models.CredentialNone, "", "")
	catalog := api.NewModelCatalog(api.NewTransport(nil, nil), bin)

	ids, err := catalog.Models(context.Background(), provider)

	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-listed", "gpt-second"}, ids)
}
