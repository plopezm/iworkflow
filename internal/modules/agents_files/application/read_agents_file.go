//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/agents_files/domain/errors"
	"iworkflow/internal/modules/agents_files/domain/models"
	"iworkflow/internal/modules/agents_files/domain/ports/outbound"
)

// AgentsFileContent is a stored AGENTS.md with its text, as the editor shows it.
type AgentsFileContent struct {
	File    models.AgentsFile
	Content string
}

// ReadAgentsFile loads one stored AGENTS.md with its content.
type ReadAgentsFile struct {
	repository outbound.AgentsFileRepository
	storage    outbound.AgentsFileStorage
}

// NewReadAgentsFile builds the use case.
func NewReadAgentsFile(repository outbound.AgentsFileRepository, storage outbound.AgentsFileStorage) *ReadAgentsFile {
	return &ReadAgentsFile{repository: repository, storage: storage}
}

// Execute returns errors.NotFound when the identifier is unknown.
func (u *ReadAgentsFile) Execute(ctx context.Context, id models.AgentsFileID) (AgentsFileContent, error) {
	file, err := u.repository.FindByID(ctx, id)
	if err != nil {
		return AgentsFileContent{}, err
	}
	if file == nil {
		return AgentsFileContent{}, errors.NotFound(id.String())
	}
	content, err := u.storage.Read(ctx, file.Path)
	if err != nil {
		return AgentsFileContent{}, err
	}
	return AgentsFileContent{File: *file, Content: string(content)}, nil
}
