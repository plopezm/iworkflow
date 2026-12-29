package application

import (
	"context"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ListProviderModels returns the models a provider offers for the bot form: the chat models, or the embeddings models of a
// provider that serves them.
type ListProviderModels struct {
	repo    outbound.ProviderRepository
	catalog outbound.ModelCatalog
}

// NewListProviderModels builds the use case.
func NewListProviderModels(repo outbound.ProviderRepository, catalog outbound.ModelCatalog) *ListProviderModels {
	return &ListProviderModels{repo: repo, catalog: catalog}
}

// Execute fails with ErrProviderNotFound for an unknown provider, with ErrEmbeddingsUnsupported when embeddings are asked of a
// provider that serves none, and with the listing error otherwise. The embeddings models are the ids that name an embedding
// model (they contain "embed", in any case).
func (u *ListProviderModels) Execute(ctx context.Context, providerID string, embeddings bool) ([]string, error) {
	provider, err := u.repo.GetProvider(ctx, providerID)
	if err != nil {
		return nil, fmt.Errorf("list provider models: %w", err)
	}
	if embeddings && !provider.SupportsEmbeddings() {
		return nil, fmt.Errorf("list provider models: %w: %s", berrors.ErrEmbeddingsUnsupported, provider.Name())
	}
	ids, err := u.catalog.Models(ctx, provider)
	if err != nil {
		return nil, fmt.Errorf("list provider models: %w", err)
	}
	if !embeddings {
		return ids, nil
	}
	return embeddingModels(ids), nil
}

// embeddingModels keeps the ids that name an embeddings model, in their order.
func embeddingModels(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.Contains(strings.ToLower(id), "embed") {
			out = append(out, id)
		}
	}
	return out
}
