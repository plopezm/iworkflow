package application

import (
	"context"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// CachedProviderModels reads the models of a provider the form can show at once: the listing already at hand, in the order
// ListProviderModels gives them. It never asks the provider, so a page render never waits for it.
type CachedProviderModels struct {
	repo  outbound.ProviderRepository
	cache outbound.ModelListingCache
}

// NewCachedProviderModels builds the use case.
func NewCachedProviderModels(repo outbound.ProviderRepository, cache outbound.ModelListingCache) *CachedProviderModels {
	return &CachedProviderModels{repo: repo, cache: cache}
}

// Execute reports the models at hand and whether there are any. An unknown provider, a provider without embeddings asked for
// embeddings, and a provider with no listing at hand all report false: the form then asks for the list as it does without it.
func (u *CachedProviderModels) Execute(ctx context.Context, providerID string, embeddings bool) ([]string, bool) {
	provider, err := u.repo.GetProvider(ctx, providerID)
	if err != nil {
		return nil, false
	}
	if embeddings && !provider.SupportsEmbeddings() {
		return nil, false
	}
	ids, ok := u.cache.Cached(provider)
	if !ok {
		return nil, false
	}
	if !embeddings {
		return ids, true
	}
	return embeddingsFirst(ids), true
}
