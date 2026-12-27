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
	claude    *claudeRunner
	codex     *codexRunner
}

// ChatOption configures ChatModels.
type ChatOption func(*ChatModels)

// WithClaudeCode sets how the claude CLI is found and run for claude-code providers. Without it the defaults apply.
func WithClaudeCode(cfg ClaudeCodeConfig) ChatOption {
	return func(c *ChatModels) { c.claude = newClaudeRunner(cfg) }
}

// WithCodex sets how the codex CLI is found and run for codex providers. Without it the defaults apply.
func WithCodex(cfg CodexConfig) ChatOption {
	return func(c *ChatModels) { c.codex = newCodexRunner(cfg) }
}

// NewChatModels builds the chat port. A nil transport gets the default one. Each ChatModels has its own claude-code
// slots, so one instance caps the CLI calls of the whole module.
func NewChatModels(providers ProviderSource, transport *Transport, opts ...ChatOption) *ChatModels {
	if transport == nil {
		transport = NewTransport(nil, nil)
	}
	chat := &ChatModels{providers: providers, transport: transport, claude: newClaudeRunner(ClaudeCodeConfig{}), codex: newCodexRunner(CodexConfig{})}
	for _, opt := range opts {
		if opt != nil {
			opt(chat)
		}
	}
	return chat
}

// For fails with ErrProviderNotFound when the provider is unknown, and with ErrInvalidProvider for a retired Anthropic
// subscription token, which is never sent.
func (c *ChatModels) For(ctx context.Context, ref models.ModelRef) (outbound.ChatModel, error) {
	provider, err := c.providers.GetProvider(ctx, ref.ProviderID)
	if err != nil {
		return nil, fmt.Errorf("chat model: %w", err)
	}
	if provider.Retired() {
		return nil, retiredProviderError(provider)
	}
	switch provider.Kind() {
	case models.KindOpenAI:
		return &openAIChat{transport: c.transport, provider: provider, model: ref.Model}, nil
	case models.KindAnthropic:
		return &anthropicChat{transport: c.transport, provider: provider, model: ref.Model}, nil
	case models.KindClaudeCode:
		return &ClaudeCodeChat{runner: c.claude, model: ref.Model}, nil
	case models.KindCodex:
		return &CodexChat{runner: c.codex, model: ref.Model}, nil
	default:
		return nil, fmt.Errorf("chat model: %w: %q is not a provider kind", berrors.ErrInvalidProvider, provider.Kind())
	}
}

// retiredProviderError says what to do with a stored Anthropic subscription token. The token itself is never in it.
func retiredProviderError(provider models.Provider) error {
	return fmt.Errorf("chat model: %w: %s stores an Anthropic subscription token, which is no longer sent: give it an API key, or create a claude-code provider for the subscription login", berrors.ErrInvalidProvider, provider.Name())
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
