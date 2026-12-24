//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// CommentOn adds a comment to an issue or to a pull or merge request. It never edits or deletes a comment.
type CommentOn struct {
	repository outbound.CodeHostSettingsRepository
	clients    outbound.CodeHostClientFactory
}

// NewCommentOn builds the use case.
func NewCommentOn(repository outbound.CodeHostSettingsRepository, clients outbound.CodeHostClientFactory) *CommentOn {
	return &CommentOn{repository: repository, clients: clients}
}

// Execute validates the project, the thread, the number and the body, then posts the comment.
func (u *CommentOn) Execute(ctx context.Context, provider models.HostingProvider, project string, kind models.ThreadKind, number uint64, body string) (models.Comment, error) {
	if err := models.ValidateProjectPath(provider, project); err != nil {
		return models.Comment{}, err
	}
	if kind != models.ThreadIssue && kind != models.ThreadChange {
		return models.Comment{}, errors.InvalidInput("the thread must be an issue or a change")
	}
	if err := models.ValidateNumber(number); err != nil {
		return models.Comment{}, err
	}
	if err := models.ValidateCommentBody(body); err != nil {
		return models.Comment{}, err
	}
	settings, err := configuredSettings(ctx, u.repository, provider)
	if err != nil {
		return models.Comment{}, err
	}
	return u.clients.ClientFor(provider).CreateComment(ctx, settings, project, kind, number, body)
}
