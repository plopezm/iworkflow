//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"
	"slices"
	"sync"
	"time"

	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// indexTTL is how long a root's listing is reused before a search lists the root again.
const indexTTL time.Duration = 5 * time.Second

// indexSnapshot is the file listing of a root. Indexing is set when a listing of that root is being built, so Files
// is the previous listing or empty, and the caller should ask again.
type indexSnapshot struct {
	Files    []string
	Indexing bool
}

// indexedRoot is the last listing of one root and its state.
type indexedRoot struct {
	files    []string
	builtAt  time.Time
	built    bool
	building bool
}

// fileIndex keeps the file listing of each local root in memory, on top of the file search port. A listing is reused
// for ttl. When it has expired, the next caller lists the root again and gets that listing; callers that arrive while
// a listing runs get the previous one with Indexing set and never start a second listing. A failed listing is not
// kept. Time is passed in, so the expiry rules are testable without sleeping.
type fileIndex struct {
	files outbound.FileSearchPort
	ttl   time.Duration
	now   func() time.Time
	mu    sync.Mutex
	roots map[string]*indexedRoot
}

// newFileIndex builds an empty index over files.
func newFileIndex(files outbound.FileSearchPort, ttl time.Duration, now func() time.Time) *fileIndex {
	return &fileIndex{files: files, ttl: ttl, now: now, roots: make(map[string]*indexedRoot)}
}

// snapshot returns the listing of root. The caller that finds the listing missing or expired lists the root itself,
// and honours ctx while it does.
func (ix *fileIndex) snapshot(ctx context.Context, root string) (indexSnapshot, error) {
	ix.mu.Lock()
	entry, known := ix.roots[root]
	if !known {
		entry = &indexedRoot{}
		ix.roots[root] = entry
	}
	if entry.built && ix.now().Sub(entry.builtAt) < ix.ttl {
		files := slices.Clone(entry.files)
		ix.mu.Unlock()
		return indexSnapshot{Files: files}, nil
	}
	if entry.building {
		files := slices.Clone(entry.files)
		ix.mu.Unlock()
		return indexSnapshot{Files: files, Indexing: true}, nil
	}
	entry.building = true
	ix.mu.Unlock()

	listed, err := ix.files.Files(ctx, root)

	ix.mu.Lock()
	defer ix.mu.Unlock()
	entry.building = false
	if err != nil {
		return indexSnapshot{}, err
	}
	entry.files = slices.Clone(listed)
	entry.builtAt = ix.now()
	entry.built = true
	return indexSnapshot{Files: slices.Clone(entry.files)}, nil
}
