//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// ListIssues returns one page of the issues of a project in the given state.
type ListIssues struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewListIssues builds the use case.
func NewListIssues(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *ListIssues {
	return &ListIssues{repository: repository, clients: clients}
}

// Execute validates the project path, then lists the page.
func (u *ListIssues) Execute(ctx context.Context, provider models.HostingProvider, project string, state models.ListState, page models.Page) ([]models.Issue, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return nil, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return nil, err
	}
	return u.clients.ClientFor(provider).ListIssues(ctx, settings, project, state, page)
}
