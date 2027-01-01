package outbound

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// SymbolSearchPort finds declarations (functions, types, templates...) by approximate name in one
// project root.
type SymbolSearchPort interface {
	// Search returns at most query.Limit() symbols whose names approximately match query, best match
	// first. root must be an absolute project root. Adapters may answer from an external index and
	// must fall back to their own index when it is unavailable, so an empty result means no match.
	Search(ctx context.Context, root string, query models.SymbolQuery) ([]models.Symbol, error)
}
