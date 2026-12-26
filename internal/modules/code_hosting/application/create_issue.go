//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// CreateIssue opens an issue in a project. It is a write: the bot reaches it only after the user approved the call.
type CreateIssue struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewCreateIssue builds the use case.
func NewCreateIssue(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *CreateIssue {
	return &CreateIssue{repository: repository, clients: clients}
}

// Execute validates the project path and the issue, then creates it.
func (u *CreateIssue) Execute(ctx context.Context, provider models.HostingProvider, project string, issue models.NewIssue) (models.Issue, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return models.Issue{}, err
	}
	draft, err := models.NewIssueDraft(issue.Title, issue.Description)
	if err != nil {
		return models.Issue{}, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return models.Issue{}, err
	}
	return u.clients.ClientFor(provider).CreateIssue(ctx, settings, project, draft)
}
