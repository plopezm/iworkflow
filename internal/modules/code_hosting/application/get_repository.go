//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// GetRepository reads one repository of the provider.
type GetRepository struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewGetRepository builds the use case.
func NewGetRepository(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *GetRepository {
	return &GetRepository{repository: repository, clients: clients}
}

// Execute validates the project path, then reads the repository.
func (u *GetRepository) Execute(ctx context.Context, provider models.HostingProvider, project string) (models.Repository, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return models.Repository{}, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return models.Repository{}, err
	}
	return u.clients.ClientFor(provider).GetRepository(ctx, settings, project)
}
