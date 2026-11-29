//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/agents_files/domain/errors"
	"iworkflow/internal/modules/agents_files/domain/models"
	"iworkflow/internal/modules/agents_files/domain/ports/outbound"
)

// UpdateAgentsFileContent replaces the text of a stored AGENTS.md. Projects it was already added to keep
// the copy they got: only the stored file changes.
type UpdateAgentsFileContent struct {
	repository outbound.AgentsFileRepository
	storage    outbound.AgentsFileStorage
}

// NewUpdateAgentsFileContent builds the use case.
func NewUpdateAgentsFileContent(repository outbound.AgentsFileRepository, storage outbound.AgentsFileStorage) *UpdateAgentsFileContent {
	return &UpdateAgentsFileContent{repository: repository, storage: storage}
}

// Execute validates the content like an upload does, then rewrites the stored file. Invalid content or an
// unknown identifier leave the file untouched.
func (u *UpdateAgentsFileContent) Execute(ctx context.Context, id models.AgentsFileID, content string) error {
	if err := models.ValidateContent([]byte(content)); err != nil {
		return err
	}
	file, err := u.repository.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if file == nil {
		return errors.NotFound(id.String())
	}
	_, err = u.storage.Store(ctx, id, []byte(content))
	return err
}
