//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// ListMergeRequests returns one page of the pull or merge requests of a project in the given state.
type ListMergeRequests struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewListMergeRequests builds the use case.
func NewListMergeRequests(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *ListMergeRequests {
	return &ListMergeRequests{repository: repository, clients: clients}
}

// Execute validates the project path, then lists the page.
func (u *ListMergeRequests) Execute(ctx context.Context, provider models.HostingProvider, project string, state models.ListState, page models.Page) ([]models.MergeRequest, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return nil, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return nil, err
	}
	return u.clients.ClientFor(provider).ListMergeRequests(ctx, settings, project, state, page)
}
