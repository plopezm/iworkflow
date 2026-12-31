// Package symbols implements outbound.SymbolSearchPort. It answers from the codegraph CLI when the
// project has a codegraph index and the CLI works, and otherwise from a light index of its own.
package symbols

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// Config tunes the searcher. Zero values select the defaults.
type Config struct {
	// CodegraphBinary is the executable name or path. Empty means "codegraph" on PATH.
	CodegraphBinary string
	// CodegraphSyncTimeout bounds `codegraph sync`. Default 15s.
	CodegraphSyncTimeout time.Duration
	// CodegraphQueryTimeout bounds `codegraph query`. Default 5s.
	CodegraphQueryTimeout time.Duration
	// IndexTTL is how long the light index is reused before it is rebuilt. Default 60s.
	IndexTTL time.Duration
	// Now is the clock used for the index TTL. Default time.Now.
	Now func() time.Time
}

// Searcher is the symbol search adapter.
type Searcher struct {
	codegraph *codegraphClient
	light     *lightIndex
}

var _ outbound.SymbolSearchPort = (*Searcher)(nil)

// NewSearcher builds a searcher from cfg.
func NewSearcher(cfg Config) *Searcher {
	return &Searcher{codegraph: newCodegraphClient(cfg), light: newLightIndex(cfg)}
}

// Search uses codegraph when root has a `.codegraph` index and the CLI answers within its limits. On any
// codegraph failure it answers from the light index instead, so a broken CLI never breaks the search.
func (s *Searcher) Search(ctx context.Context, root string, query models.SymbolQuery) ([]models.Symbol, error) {
	if !filepath.IsAbs(root) {
		return nil, treeerrors.InvalidPath(root) //nolint:wrapcheck // domain error, text shown to the user
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("symbol search cancelled: %w", err)
	}
	if found, ok := s.codegraph.search(ctx, root, query); ok {
		return found, nil
	}
	return s.light.Search(ctx, root, query)
}
