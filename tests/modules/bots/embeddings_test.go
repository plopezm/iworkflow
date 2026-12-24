package bots_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// providerEmbeddings is an OpenAI-compatible embeddings server: it checks the bearer token and answers with the
// keyword vectors, in the order of the input, carrying the index field.
func providerEmbeddings(t *testing.T, token string, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		data := make([]item, 0, len(body.Input))
		for i, text := range body.Input {
			lower := strings.ToLower(text)
			data = append(data, item{Index: i, Embedding: []float32{
				float32(strings.Count(lower, "alpha")),
				float32(strings.Count(lower, "beta")),
				float32(strings.Count(lower, "gamma")),
			}})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(server.Close)
	return server
}

// embeddingDeps wires the real embeddings adapter, the real provider repository and a per-bot store under a temp dir.
func embeddingDeps(t *testing.T, provider models.Provider) (application.MemoryDeps, *persistence.Repository) {
	t.Helper()
	main := dbtest.New(t)
	repo := persistence.NewRepository(main)
	require.NoError(t, repo.SaveProvider(context.Background(), provider))
	bot, err := models.NewBot("a1", models.BotSpec{
		Name:      "Gardener",
		Chat:      models.ModelRef{ProviderID: provider.ID(), Model: "chat"},
		Embedding: models.ModelRef{ProviderID: provider.ID(), Model: "emb-1"},
		Workdir:   "/work/a1",
	})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(context.Background(), bot))
	stores, err := persistence.NewMemoryStores(filepath.Join(t.TempDir(), "bots"))
	require.NoError(t, err)
	embedders := api.NewEmbedders(repo, api.NewTransport(&http.Client{Timeout: 5 * time.Second}, nil))
	return application.MemoryDeps{
		Bots: repo, Stores: stores, Embedders: embedders, Clock: fixedClock{at: integrationNow},
		IDs: &sequenceIDs{}, Chunking: models.ChunkOptions{MaxChars: 200, Overlap: 0},
	}, repo
}

func TestEmbeddingsFromProviderFeedHybridSearch(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	server := providerEmbeddings(t, "sk-int", &calls)
	provider, err := models.NewProvider("p", "Local", models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "sk-int")
	require.NoError(t, err)
	deps, _ := embeddingDeps(t, provider)

	write, err := application.NewSaveMemory(deps).Execute(ctx, "a1", "alpha alpha note about gardens")
	require.NoError(t, err)
	assert.True(t, write.Embedded, "the provider answered, so the memory is vector-indexed")
	require.NoError(t, write.EmbedError)

	found, err := application.NewSearchMemory(deps).Execute(ctx, "a1", "alpha", 3)

	require.NoError(t, err)
	assert.Equal(t, application.SearchHybrid, found.Mode, "a chunk made with the bot's embeddings model ranked")
	require.NotEmpty(t, found.Hits)
	assert.Contains(t, found.Hits[0].Text, "alpha")
	assert.Equal(t, 0, found.StaleChunks)
	assert.Greater(t, calls.Load(), int32(0), "the query was embedded by the provider")
}

func TestSearchFallsBackToLexicalWhenProviderRefusesTheKey(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	server := providerEmbeddings(t, "sk-right", &calls)
	provider, err := models.NewProvider("p", "Local", models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "sk-wrong")
	require.NoError(t, err)
	deps, _ := embeddingDeps(t, provider)

	write, err := application.NewSaveMemory(deps).Execute(ctx, "a1", "alpha note")

	require.NoError(t, err, "the memory is kept even though the embeddings failed")
	assert.False(t, write.Embedded)
	require.ErrorIs(t, write.EmbedError, berrors.ErrEmbedding)
	assert.NotContains(t, write.EmbedError.Error(), "sk-wrong", "the credential never reaches the error")
	found, err := application.NewSearchMemory(deps).Execute(ctx, "a1", "alpha", 3)
	require.NoError(t, err)
	assert.Equal(t, application.SearchLexical, found.Mode)
	require.NotEmpty(t, found.Hits, "the lexical ranking still finds the memory")
}

func TestAnthropicProviderKeepsMemoryLexicalOnly(t *testing.T) {
	ctx := context.Background()
	provider, err := models.NewProvider("p", "Claude", models.KindAnthropic, models.CredentialAPIKey, "https://api.anthropic.com", "sk-ant")
	require.NoError(t, err)
	deps, _ := embeddingDeps(t, provider)

	write, err := application.NewSaveMemory(deps).Execute(ctx, "a1", "alpha note")

	require.NoError(t, err)
	assert.False(t, write.Embedded)
	require.True(t, errors.Is(write.EmbedError, berrors.ErrEmbeddingsUnsupported), "chat-only providers say so")
	assert.NotContains(t, write.EmbedError.Error(), "sk-ant")
}
