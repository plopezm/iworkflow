//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// ReadMergeRequest reads one pull or merge request of a project by its number.
type ReadMergeRequest struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewReadMergeRequest builds the use case.
func NewReadMergeRequest(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *ReadMergeRequest {
	return &ReadMergeRequest{repository: repository, clients: clients}
}

// Execute validates the project path and the number, then reads the request.
func (u *ReadMergeRequest) Execute(ctx context.Context, provider models.HostingProvider, project string, number uint64) (models.MergeRequest, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return models.MergeRequest{}, err
	}
	if err := models.ValidateNumber(number); err != nil {
		return models.MergeRequest{}, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return models.MergeRequest{}, err
	}
	return u.clients.ClientFor(provider).GetMergeRequest(ctx, settings, project, number)
}
