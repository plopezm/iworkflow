//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"strings"

	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// OpenMergeRequest opens a pull or merge request from one branch into another. It never merges or closes one: merging stays
// in the task flow of the user.
type OpenMergeRequest struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewOpenMergeRequest builds the use case.
func NewOpenMergeRequest(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *OpenMergeRequest {
	return &OpenMergeRequest{repository: repository, clients: clients}
}

// Execute validates the project path and the request, then opens it.
func (u *OpenMergeRequest) Execute(ctx context.Context, provider models.HostingProvider, project string, request models.NewMergeRequest) (models.MergeRequest, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return models.MergeRequest{}, err
	}
	if err := models.ValidateNewMergeRequest(request); err != nil {
		return models.MergeRequest{}, err
	}
	request.Title = strings.TrimSpace(request.Title)
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return models.MergeRequest{}, err
	}
	return u.clients.ClientFor(provider).CreateMergeRequest(ctx, settings, project, request)
}
