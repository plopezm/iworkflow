package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/memorygen"
)

// InsertKnowledgeSource records a memory as a source. A second source of the same kind and locator is refused by the table.
func (s *memoryStore) InsertKnowledgeSource(ctx context.Context, source models.KnowledgeSource) error {
	err := s.queries.InsertKnowledgeSource(ctx, memorygen.InsertKnowledgeSourceParams{
		MemoryID: source.ID(), Kind: string(source.Kind()), Locator: source.Locator(),
	})
	if err != nil {
		return storageError(err)
	}
	return nil
}

// FindKnowledgeSource returns the source of the kind and locator, or ErrKnowledgeNotFound.
func (s *memoryStore) FindKnowledgeSource(ctx context.Context, kind models.KnowledgeKind, locator string) (models.KnowledgeSource, error) {
	row, err := s.queries.FindKnowledgeSource(ctx, memorygen.FindKnowledgeSourceParams{Kind: string(kind), Locator: locator})
	if errors.Is(err, sql.ErrNoRows) {
		return models.KnowledgeSource{}, berrors.ErrKnowledgeNotFound
	}
	if err != nil {
		return models.KnowledgeSource{}, storageError(err)
	}
	return toKnowledgeSource(row)
}

// GetKnowledgeSource returns the source with the id, or ErrKnowledgeNotFound.
func (s *memoryStore) GetKnowledgeSource(ctx context.Context, id string) (models.KnowledgeSource, error) {
	row, err := s.queries.GetKnowledgeSource(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.KnowledgeSource{}, berrors.ErrKnowledgeNotFound
	}
	if err != nil {
		return models.KnowledgeSource{}, storageError(err)
	}
	return toKnowledgeSource(row)
}

// ListKnowledgeSources returns every source, ordered by locator.
func (s *memoryStore) ListKnowledgeSources(ctx context.Context) ([]models.KnowledgeSource, error) {
	rows, err := s.queries.ListKnowledgeSources(ctx)
	if err != nil {
		return nil, storageError(err)
	}
	sources := make([]models.KnowledgeSource, 0, len(rows))
	for _, row := range rows {
		source, err := toKnowledgeSource(row)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// CountKnowledgeSources returns how many sources the bot keeps.
func (s *memoryStore) CountKnowledgeSources(ctx context.Context) (int, error) {
	count, err := s.queries.CountKnowledgeSources(ctx)
	if err != nil {
		return 0, storageError(err)
	}
	return int(count), nil
}

// toKnowledgeSource rebuilds a stored source through the domain constructor, so a row that breaks an invariant is reported.
func toKnowledgeSource(row memorygen.KnowledgeSource) (models.KnowledgeSource, error) {
	source, err := models.NewKnowledgeSource(row.MemoryID, models.KnowledgeKind(row.Kind), row.Locator)
	if err != nil {
		return models.KnowledgeSource{}, fmt.Errorf("%w: stored knowledge source %s: %w", berrors.ErrMemoryStorage, row.MemoryID, err)
	}
	return source, nil
}

// InsertKnowledgeFolderFile links the memory of a file to its folder source. The table refuses a second file of one name in
// the folder.
func (s *memoryStore) InsertKnowledgeFolderFile(ctx context.Context, folderID string, file models.FolderFile) error {
	err := s.queries.InsertKnowledgeFolderFile(ctx, memorygen.InsertKnowledgeFolderFileParams{
		MemoryID: file.MemoryID, FolderID: folderID, File: file.Name,
	})
	if err != nil {
		return storageError(err)
	}
	return nil
}

// ListKnowledgeFolderFiles returns the files of a folder source, ordered by name.
func (s *memoryStore) ListKnowledgeFolderFiles(ctx context.Context, folderID string) ([]models.FolderFile, error) {
	rows, err := s.queries.ListKnowledgeFolderFiles(ctx, folderID)
	if err != nil {
		return nil, storageError(err)
	}
	files := make([]models.FolderFile, 0, len(rows))
	for _, row := range rows {
		files = append(files, models.FolderFile{MemoryID: row.MemoryID, Name: row.File})
	}
	return files, nil
}

// GetKnowledgeFolderFile returns the folder of a file memory, or ErrKnowledgeNotFound.
func (s *memoryStore) GetKnowledgeFolderFile(ctx context.Context, memoryID string) (models.FolderMember, error) {
	row, err := s.queries.GetKnowledgeFolderFile(ctx, memoryID)
	if errors.Is(err, sql.ErrNoRows) {
		return models.FolderMember{}, berrors.ErrKnowledgeNotFound
	}
	if err != nil {
		return models.FolderMember{}, storageError(err)
	}
	return models.FolderMember{FolderID: row.FolderID, Name: row.File}, nil
}
