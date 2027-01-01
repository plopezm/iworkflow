//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// SearchProjectSymbols finds the declarations of one project root by approximate name. A local root is searched through
// the local symbol index; a root on a node is searched by the node.
type SearchProjectSymbols struct {
	roots   outbound.WorkspaceRootPort
	symbols outbound.SymbolSearchPort
	node    outbound.RemoteSymbolSearchPort
}

// NewSearchProjectSymbols builds the use case. node answers the roots that live on a node; it may be nil, and then such a
// root fails.
func NewSearchProjectSymbols(roots outbound.WorkspaceRootPort, symbols outbound.SymbolSearchPort, node outbound.RemoteSymbolSearchPort) *SearchProjectSymbols {
	return &SearchProjectSymbols{roots: roots, symbols: symbols, node: node}
}

// Execute resolves the root of scope and returns at most limit declarations whose names approximately match text.
func (u *SearchProjectSymbols) Execute(ctx context.Context, scope models.ProjectScope, text string, limit int) ([]models.Symbol, error) {
	query, err := models.NewSymbolQuery(text, limit)
	if err != nil {
		return nil, err
	}
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return nil, err
	}
	if root.NodeID != "" {
		if u.node == nil {
			return nil, noNodeAccess()
		}
		return u.node.SearchSymbols(ctx, scope, query)
	}
	return u.symbols.Search(ctx, root.Path, query)
}
