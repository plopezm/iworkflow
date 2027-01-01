//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"
	"time"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// SearchEverywhere looks for a text in the files of one project root: the file names and paths approximately, and
// the content literally. A local root is searched through its in-memory file index; a root on a node is searched by
// the node.
type SearchEverywhere struct {
	roots         outbound.WorkspaceRootPort
	index         *fileIndex
	searcher      outbound.ContentSearchPort
	remoteFiles   outbound.RemoteFileSearchPort
	remoteContent outbound.RemoteContentSearchPort
}

// NewSearchEverywhere builds the use case. remoteFiles and remoteContent serve a root on a node; they may be nil when
// no node is reachable, and then such a root fails.
func NewSearchEverywhere(
	roots outbound.WorkspaceRootPort,
	files outbound.FileSearchPort,
	searcher outbound.ContentSearchPort,
	remoteFiles outbound.RemoteFileSearchPort,
	remoteContent outbound.RemoteContentSearchPort,
) *SearchEverywhere {
	return &SearchEverywhere{
		roots:         roots,
		index:         newFileIndex(files, indexTTL, time.Now),
		searcher:      searcher,
		remoteFiles:   remoteFiles,
		remoteContent: remoteContent,
	}
}

// Execute resolves the root of scope and searches it for query. An empty query returns an empty result without
// searching. File hits and content hits are bounded by models.MaxEverywhereFiles and models.MaxEverywhereContentFiles.
func (u *SearchEverywhere) Execute(ctx context.Context, scope models.ProjectScope, query string) (models.SearchEverywhereResult, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.SearchEverywhereResult{}, err
	}
	if query == "" {
		return models.SearchEverywhereResult{}, nil
	}
	files, indexing, err := u.listFiles(ctx, scope, root)
	if err != nil {
		return models.SearchEverywhereResult{}, err
	}
	result := models.SearchEverywhereResult{Indexing: indexing}
	hits := rankFuzzy(files, query, models.MaxEverywhereFiles+1)
	if len(hits) > models.MaxEverywhereFiles {
		result.FilesTruncated = true
		hits = hits[:models.MaxEverywhereFiles]
	}
	result.Files = hits

	content, err := u.searchContent(ctx, scope, root, query)
	if err != nil {
		return models.SearchEverywhereResult{}, err
	}
	if len(content.Files) > models.MaxEverywhereContentFiles {
		result.ContentTruncated = true
		content.Files = content.Files[:models.MaxEverywhereContentFiles]
	}
	result.ContentTruncated = result.ContentTruncated || content.Truncated
	result.Content = content.Files
	return result, nil
}

// listFiles returns the files of root and whether the local index is still being built. A root on a node is listed by
// the node and never has an index.
func (u *SearchEverywhere) listFiles(ctx context.Context, scope models.ProjectScope, root models.WorkspaceRoot) ([]string, bool, error) {
	if root.NodeID != "" {
		if u.remoteFiles == nil {
			return nil, false, noNodeAccess()
		}
		files, err := u.remoteFiles.Files(ctx, scope)
		return files, false, err
	}
	snap, err := u.index.snapshot(ctx, root.Path)
	if err != nil {
		return nil, false, err
	}
	return snap.Files, snap.Indexing, nil
}

// searchContent looks for query as a literal, case-insensitively, in root. A root on a node is searched by the node.
func (u *SearchEverywhere) searchContent(ctx context.Context, scope models.ProjectScope, root models.WorkspaceRoot, query string) (models.ContentResult, error) {
	content, err := models.NewContentQuery(query, false, false, false)
	if err != nil {
		return models.ContentResult{}, err
	}
	if root.NodeID != "" {
		if u.remoteContent == nil {
			return models.ContentResult{}, noNodeAccess()
		}
		return u.remoteContent.Search(ctx, scope, content)
	}
	return u.searcher.Search(ctx, root.Path, content)
}
