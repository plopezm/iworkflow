package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// stubListingCache holds the listings at hand of each provider id.
type stubListingCache struct {
	ids map[string][]string
}

func (s *stubListingCache) Cached(provider models.Provider) ([]string, bool) {
	ids, ok := s.ids[provider.ID()]
	return ids, ok
}

func TestCachedProviderModelsReturnsTheListingAtHandWithoutAskingTheProvider(t *testing.T) {
	repo := newListModelsRepo(t)
	cache := &stubListingCache{ids: map[string][]string{"oa": {"gpt-a"}}}

	ids, ok := application.NewCachedProviderModels(repo, cache).Execute(context.Background(), "oa", false)

	assert.True(t, ok)
	assert.Equal(t, []string{"gpt-a"}, ids)
}

func TestCachedProviderModelsOrdersEmbeddingsFirstLikeTheListing(t *testing.T) {
	repo := newListModelsRepo(t)
	cache := &stubListingCache{ids: map[string][]string{"oa": {"gpt-a", "text-embedding-3-small"}}}

	ids, ok := application.NewCachedProviderModels(repo, cache).Execute(context.Background(), "oa", true)

	assert.True(t, ok)
	assert.Equal(t, []string{"text-embedding-3-small", "gpt-a"}, ids)
}

func TestCachedProviderModelsIsNotReadyWithoutAListingOrForAnUnknownOrChatOnlyProvider(t *testing.T) {
	repo := newListModelsRepo(t)
	cache := &stubListingCache{ids: map[string][]string{"oa": {"gpt-a"}}}
	uc := application.NewCachedProviderModels(repo, cache)

	_, ok := uc.Execute(context.Background(), "an", false)
	assert.False(t, ok, "no listing at hand: the form asks for it, as before")
	_, ok = uc.Execute(context.Background(), "missing", false)
	assert.False(t, ok, "an unknown provider has no listing")
	_, ok = uc.Execute(context.Background(), "an", true)
	assert.False(t, ok, "a chat-only provider has no embeddings listing")
}
