//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// GetIssue reads one issue of a project by its number.
type GetIssue struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewGetIssue builds the use case.
func NewGetIssue(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *GetIssue {
	return &GetIssue{repository: repository, clients: clients}
}

// Execute validates the project path and the number, then reads the issue.
func (u *GetIssue) Execute(ctx context.Context, provider models.HostingProvider, project string, number uint64) (models.Issue, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return models.Issue{}, err
	}
	if err := models.ValidateNumber(number); err != nil {
		return models.Issue{}, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return models.Issue{}, err
	}
	return u.clients.ClientFor(provider).GetIssue(ctx, settings, project, number)
}
