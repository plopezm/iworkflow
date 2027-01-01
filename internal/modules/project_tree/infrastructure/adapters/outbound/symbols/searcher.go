// Package symbols implements outbound.SymbolSearchPort. It answers from the codegraph CLI when the project has a codegraph
// index and the CLI works, and otherwise from the symbol index of its workspace: one index per git repository, shared by
// its task worktrees, kept in memory while it is used and on disk under Config.IndexDir.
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
	// IndexDir is the folder where each workspace index is kept between runs, one file per workspace. Empty keeps the
	// indexes in memory only.
	IndexDir string
	// IndexDebounce is how long the changes of a workspace are collected before it refreshes. Default 1s.
	IndexDebounce time.Duration
	// IndexIdle is how long an index unused by any search stays in memory. Default 10 minutes.
	IndexIdle time.Duration
	// IndexWorkers bounds the refreshes that run at once. Default 2.
	IndexWorkers int
	// IndexMaxAge makes a search refresh a root in background once its last refresh is older than this. Zero disables it;
	// a node sets it, since no signal reaches it for the changes of its worktrees.
	IndexMaxAge time.Duration
	// Now is the clock of the codegraph sync interval and of the index age. Default time.Now.
	Now func() time.Time
}

// IndexStatus is what the symbol index holds for one root, for the screens and the tests.
type IndexStatus struct {
	// Loaded reports whether the index of the workspace is in memory.
	Loaded bool
	// Running reports whether a refresh of the workspace runs now.
	Running bool
	// Refreshes counts the completed refreshes of the root.
	Refreshes int
	// Files counts the files the root holds in the index.
	Files int
}

// Stats describes the indexing of the searcher as a whole.
type Stats struct {
	// PeakRunning is the largest number of refreshes that ran at once.
	PeakRunning int
}

// Searcher is the symbol search adapter.
type Searcher struct {
	codegraph *codegraphClient
	index     *manager
}

var _ outbound.SymbolSearchPort = (*Searcher)(nil)

// DefaultIndexDir is the folder of the symbol indexes inside the data folder of the application (IWF_HOME).
func DefaultIndexDir(dataDir string) string {
	return filepath.Join(dataDir, "index")
}

// NewSearcher builds a searcher from cfg and starts the background work of its index. Close stops it.
func NewSearcher(cfg Config) *Searcher {
	return &Searcher{codegraph: newCodegraphClient(cfg), index: newManager(cfg)}
}

// Search uses codegraph when root has a `.codegraph` index and the CLI answers within its limits. On any
// codegraph failure it answers from the symbol index instead, so a broken CLI never breaks the search.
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
	return s.index.search(ctx, root, query)
}

// Changed tells the index that files of root changed. The refresh follows after the debounce, and it never blocks. It refreshes
// an index that exists and never creates one.
func (s *Searcher) Changed(root string) {
	if filepath.IsAbs(root) {
		s.index.changed(root)
	}
}

// Release drops the index of the workspace of root from memory. Its file is kept, and it is loaded again on the next use.
func (s *Searcher) Release(root string) {
	if filepath.IsAbs(root) {
		s.index.release(root)
	}
}

// Forget drops the index of the workspace of root from memory and deletes its file. Call it when the workspace is deleted.
func (s *Searcher) Forget(root string) {
	if filepath.IsAbs(root) {
		s.index.forget(root)
	}
}

// Status reports the index of root.
func (s *Searcher) Status(root string) IndexStatus {
	if !filepath.IsAbs(root) {
		return IndexStatus{}
	}
	return s.index.status(root)
}

// Stats reports the indexing as a whole.
func (s *Searcher) Stats() Stats {
	return s.index.stats()
}

// Close stops the background refreshes and waits for them. A searcher that is closed still answers searches, from the
// indexes it holds, but refreshes nothing in background.
func (s *Searcher) Close() {
	s.index.close()
}

// Prewarm builds the index of root in background, for a task that starts on its workspace. Unlike Changed it may create the
// index: a task event is the reason a workspace gets one, with a search.
func (s *Searcher) Prewarm(root string) {
	if filepath.IsAbs(root) {
		s.index.prewarm(root)
	}
}

// Loaded lists one root of each workspace whose index is in memory.
func (s *Searcher) Loaded() []string {
	return s.index.loaded()
}
