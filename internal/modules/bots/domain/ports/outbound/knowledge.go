package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// KnowledgeLog is the knowledge sources of a bot: which of its memories were ingested as a text or a web page, and from
// where. A source is removed with its memory.
type KnowledgeLog interface {
	// InsertKnowledgeSource records a memory as a source. The table refuses a second source of the same kind and locator.
	InsertKnowledgeSource(ctx context.Context, source models.KnowledgeSource) error
	// FindKnowledgeSource returns the source of the kind and locator. It fails with ErrKnowledgeNotFound.
	FindKnowledgeSource(ctx context.Context, kind models.KnowledgeKind, locator string) (models.KnowledgeSource, error)
	// GetKnowledgeSource returns the source with the id. It fails with ErrKnowledgeNotFound.
	GetKnowledgeSource(ctx context.Context, id string) (models.KnowledgeSource, error)
	// ListKnowledgeSources returns every source, ordered by locator.
	ListKnowledgeSources(ctx context.Context) ([]models.KnowledgeSource, error)
	// CountKnowledgeSources returns how many sources the bot keeps.
	CountKnowledgeSources(ctx context.Context) (int, error)
}
