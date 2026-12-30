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
// provider that serves none, and with the listing error otherwise. For embeddings every listed model is offered, the ids that
// name an embedding model (they contain "embed", in any case) first.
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
	return embeddingsFirst(ids), nil
}

// embeddingsFirst returns every id, the ones that name an embeddings model first; each group keeps its order.
func embeddingsFirst(ids []string) []string {
	embeddings := make([]string, 0, len(ids))
	others := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.Contains(strings.ToLower(id), "embed") {
			embeddings = append(embeddings, id)
		} else {
			others = append(others, id)
		}
	}
	return append(embeddings, others...)
}
