//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// SearchProjectContent finds the project files whose content matches a query.
type SearchProjectContent struct {
	roots    outbound.WorkspaceRootPort
	searcher outbound.ContentSearchPort
	remote   outbound.RemoteContentSearchPort
}

// NewSearchProjectContent builds the use case. remote searches a task on an irelay node; it may be nil.
func NewSearchProjectContent(roots outbound.WorkspaceRootPort, searcher outbound.ContentSearchPort, remote outbound.RemoteContentSearchPort) *SearchProjectContent {
	return &SearchProjectContent{roots: roots, searcher: searcher, remote: remote}
}

// Execute resolves the project root and searches it. A root on a node is searched on the node.
func (u *SearchProjectContent) Execute(ctx context.Context, scope models.ProjectScope, query models.ContentQuery) (models.ContentResult, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.ContentResult{}, err
	}
	if root.NodeID != "" {
		if u.remote == nil {
			return models.ContentResult{}, noNodeAccess()
		}
		return u.remote.Search(ctx, scope, query)
	}
	return u.searcher.Search(ctx, root.Path, query)
}
