//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// ListRepositories returns one page of the repositories the provider token can read.
type ListRepositories struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewListRepositories builds the use case.
func NewListRepositories(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *ListRepositories {
	return &ListRepositories{repository: repository, clients: clients}
}

// Execute returns the page; the page bounds are checked by models.NewPage before this point.
func (u *ListRepositories) Execute(ctx context.Context, provider models.HostingProvider, page models.Page) ([]models.Repository, error) {
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return nil, err
	}
	return u.clients.ClientFor(provider).ListRepositories(ctx, settings, page)
}
