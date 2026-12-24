package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// fakeProviders is a provider source backed by a map.
type fakeProviders map[string]models.Provider

func (f fakeProviders) GetProvider(_ context.Context, id string) (models.Provider, error) {
	provider, ok := f[id]
	if !ok {
		return models.Provider{}, berrors.ErrProviderNotFound
	}
	return provider, nil
}

// recordingSleeper records the waits instead of sleeping.
type recordingSleeper struct{ waits []time.Duration }

func (s *recordingSleeper) Sleep(_ context.Context, d time.Duration) error {
	s.waits = append(s.waits, d)
	return nil
}

// newProvider builds a provider with id "p". An empty secret means a local server without credentials.
func newProvider(t *testing.T, kind models.ProviderKind, credential models.CredentialKind, baseURL string, secret string) models.Provider {
	t.Helper()
	provider, err := models.NewProvider("p", "Test provider", kind, credential, baseURL, secret)
	require.NoError(t, err)
	return provider
}

// chatModel builds the chat model of provider "p" with the given model name.
func chatModel(t *testing.T, provider models.Provider, sleep api.Sleeper, modelName string) outbound.ChatModel {
	t.Helper()
	chat := api.NewChatModels(fakeProviders{provider.ID(): provider}, api.NewTransport(&http.Client{Timeout: 5 * time.Second}, sleep))
	model, err := chat.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: modelName})
	require.NoError(t, err)
	return model
}

// embedder builds the embedder of provider "p" with the given model name.
func embedder(t *testing.T, provider models.Provider, modelName string) outbound.Embedder {
	t.Helper()
	embedders := api.NewEmbedders(fakeProviders{provider.ID(): provider}, api.NewTransport(&http.Client{Timeout: 5 * time.Second}, nil))
	out, err := embedders.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: modelName})
	require.NoError(t, err)
	return out
}

// serve starts a test server that closes with the test.
func serve(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

// decodeBody reads a JSON request body into a generic map.
func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
	return body
}

// writeJSON answers with a JSON body.
func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// Wire answers for the happy paths.
const (
	openAIAnswer    = `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`
	anthropicAnswer = `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`
)
