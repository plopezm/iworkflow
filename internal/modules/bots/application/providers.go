// Package application holds the use cases of the bots module.
package application

import (
	"context"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ProviderInput is the editable data of a model provider.
type ProviderInput struct {
	Name       string
	Kind       models.ProviderKind
	Credential models.CredentialKind
	BaseURL    string
	// Secret is the API key of an API provider. On update an empty value keeps the stored secret, because screens never
	// show it; ClearSecret removes it explicitly. An empty Credential also keeps the stored kind. A subscription provider
	// (claude-code, codex) stores neither: switching a provider to that kind drops its secret and credential.
	Secret      string
	ClearSecret bool
}

// withoutSubscriptionFields drops what a subscription kind does not store and the editor hides for it: the key and the base
// URL. The editor still submits those fields, so a value left in them is ignored, not refused. The credential is kept: the
// domain refuses one, so a stored token is never discarded without the user choosing another credential first.
func withoutSubscriptionFields(input ProviderInput) ProviderInput {
	if !models.IsSubscription(input.Kind) {
		return input
	}
	input.BaseURL, input.Secret, input.ClearSecret = "", "", false
	return input
}

// ListProviders returns the configured providers.
type ListProviders struct{ repo outbound.ProviderRepository }

// NewListProviders builds the use case.
func NewListProviders(repo outbound.ProviderRepository) *ListProviders {
	return &ListProviders{repo: repo}
}

// Execute returns the providers ordered by name.
func (u *ListProviders) Execute(ctx context.Context) ([]models.Provider, error) {
	providers, err := u.repo.ListProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	return providers, nil
}

// CreateProvider adds a provider.
type CreateProvider struct {
	repo outbound.ProviderRepository
	ids  outbound.IDGenerator
}

// NewCreateProvider builds the use case.
func NewCreateProvider(repo outbound.ProviderRepository, ids outbound.IDGenerator) *CreateProvider {
	return &CreateProvider{repo: repo, ids: ids}
}

// Execute fails with ErrInvalidProvider.
func (u *CreateProvider) Execute(ctx context.Context, input ProviderInput) (models.Provider, error) {
	input = withoutSubscriptionFields(input)
	provider, err := models.NewProvider(u.ids.NewID(), input.Name, input.Kind, input.Credential, input.BaseURL, input.Secret)
	if err != nil {
		return models.Provider{}, fmt.Errorf("create provider: %w", err)
	}
	if err := u.repo.SaveProvider(ctx, provider); err != nil {
		return models.Provider{}, fmt.Errorf("create provider: %w", err)
	}
	return provider, nil
}

// UpdateProvider edits a provider.
type UpdateProvider struct {
	repo outbound.ProviderRepository
	bots outbound.BotRepository
}

// NewUpdateProvider builds the use case. The bots are read to keep a provider that serves embeddings capable of them.
func NewUpdateProvider(repo outbound.ProviderRepository, bots outbound.BotRepository) *UpdateProvider {
	return &UpdateProvider{repo: repo, bots: bots}
}

// Execute fails with ErrProviderNotFound or ErrInvalidProvider; the latter also when the new kind has no embeddings
// endpoint but a bot still uses the provider for its embeddings.
func (u *UpdateProvider) Execute(ctx context.Context, id string, input ProviderInput) (models.Provider, error) {
	// A key field of only spaces is blank: it keeps the stored key, as an empty one does.
	input.Secret = strings.TrimSpace(input.Secret)
	input = withoutSubscriptionFields(input)
	current, err := u.repo.GetProvider(ctx, id)
	if err != nil {
		return models.Provider{}, fmt.Errorf("update provider: %w", err)
	}
	secret, credential := input.Secret, input.Credential
	switch {
	case models.IsSubscription(input.Kind):
		// The stored key goes, but a credential the caller chose is left to the domain, which refuses it as on create.
		secret = ""
	case input.ClearSecret:
		secret = ""
	case secret == "":
		secret = current.Secret()
	}
	if credential == "" && !models.IsSubscription(input.Kind) {
		credential = current.Credential()
		if credential == models.CredentialNone {
			credential = models.CredentialAPIKey // leaving claude-code: the provider needs a credential kind again
		}
	}
	provider, err := models.NewProvider(id, input.Name, input.Kind, credential, input.BaseURL, secret)
	if err != nil {
		return models.Provider{}, fmt.Errorf("update provider: %w", err)
	}
	if keepsStoredSecret(input, current) && !models.SameEndpoint(current.BaseURL(), provider.BaseURL()) {
		return models.Provider{}, fmt.Errorf("update provider: %w: the base URL changed, so the stored key would be sent to another endpoint; type the key again, or check \"clear stored key\"", berrors.ErrInvalidProvider)
	}
	if !provider.SupportsEmbeddings() {
		if err := u.ensureNoEmbeddingBot(ctx, provider); err != nil {
			return models.Provider{}, fmt.Errorf("update provider: %w", err)
		}
	}
	if err := u.repo.UpdateProvider(ctx, provider); err != nil {
		return models.Provider{}, fmt.Errorf("update provider: %w", err)
	}
	return provider, nil
}

// keepsStoredSecret reports whether the update keeps the stored key: no new key is typed, the key is not cleared, and the
// provider does not become a subscription one (which stores none).
func keepsStoredSecret(input ProviderInput, current models.Provider) bool {
	return current.HasSecret() && !models.IsSubscription(input.Kind) && !input.ClearSecret && input.Secret == ""
}

func (u *UpdateProvider) ensureNoEmbeddingBot(ctx context.Context, provider models.Provider) error {
	bots, err := u.bots.ListBots(ctx)
	if err != nil {
		return fmt.Errorf("list bots: %w", err)
	}
	for _, bot := range bots {
		if bot.Embedding().ProviderID == provider.ID() {
			return fmt.Errorf("%w: bot %q uses it for embeddings, which %s does not offer", berrors.ErrInvalidProvider, bot.Name(), provider.Kind())
		}
	}
	return nil
}

// DeleteProvider removes a provider no bot uses.
type DeleteProvider struct{ repo outbound.ProviderRepository }

// NewDeleteProvider builds the use case.
func NewDeleteProvider(repo outbound.ProviderRepository) *DeleteProvider {
	return &DeleteProvider{repo: repo}
}

// Execute fails with ErrProviderNotFound or ErrProviderInUse.
func (u *DeleteProvider) Execute(ctx context.Context, id string) error {
	if err := u.repo.DeleteProvider(ctx, id); err != nil {
		return fmt.Errorf("delete provider: %w", err)
	}
	return nil
}
