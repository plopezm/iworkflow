package api

import (
	"context"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ProviderSource reads a provider by id. The persistence repository satisfies it.
type ProviderSource interface {
	GetProvider(ctx context.Context, id string) (models.Provider, error)
}

// ChatModels resolves the chat model of a model reference through its provider and picks the adapter.
type ChatModels struct {
	providers ProviderSource
	transport *Transport
}

// NewChatModels builds the chat port. A nil transport gets the default one.
func NewChatModels(providers ProviderSource, transport *Transport) *ChatModels {
	if transport == nil {
		transport = NewTransport(nil, nil)
	}
	return &ChatModels{providers: providers, transport: transport}
}

// For fails with ErrProviderNotFound when the provider is unknown.
func (c *ChatModels) For(ctx context.Context, ref models.ModelRef) (outbound.ChatModel, error) {
	provider, err := c.providers.GetProvider(ctx, ref.ProviderID)
	if err != nil {
		return nil, fmt.Errorf("chat model: %w", err)
	}
	switch provider.Kind() {
	case models.KindOpenAI:
		return &openAIChat{transport: c.transport, provider: provider, model: ref.Model}, nil
	case models.KindAnthropic:
		return &anthropicChat{transport: c.transport, provider: provider, model: ref.Model}, nil
	default:
		return nil, fmt.Errorf("chat model: %w: %q is not a provider kind", berrors.ErrInvalidProvider, provider.Kind())
	}
}

// Embedders resolves the embeddings model of a model reference through its provider.
type Embedders struct {
	providers ProviderSource
	transport *Transport
}

// NewEmbedders builds the embeddings port. A nil transport gets the default one.
func NewEmbedders(providers ProviderSource, transport *Transport) *Embedders {
	if transport == nil {
		transport = NewTransport(nil, nil)
	}
	return &Embedders{providers: providers, transport: transport}
}

// For fails with ErrEmbeddingsUnsupported for a provider that serves chat only (Anthropic).
func (e *Embedders) For(ctx context.Context, ref models.ModelRef) (outbound.Embedder, error) {
	provider, err := e.providers.GetProvider(ctx, ref.ProviderID)
	if err != nil {
		return nil, fmt.Errorf("embeddings: %w", err)
	}
	if !provider.SupportsEmbeddings() {
		return nil, fmt.Errorf("embeddings: %w: %s", berrors.ErrEmbeddingsUnsupported, provider.Name())
	}
	return &openAIEmbedder{transport: e.transport, provider: provider, model: ref.Model}, nil
}

// deref returns the text behind a nullable provider field.
func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}
