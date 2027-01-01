//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// ResolveImport answers a click on an import or a path: the project files the import statement on the line of the file names.
// A root on a node is resolved by the node; any other root is resolved on this PC.
type ResolveImport struct {
	roots outbound.WorkspaceRootPort
	local outbound.NavigationPort
	node  outbound.RemoteNavigationPort
}

// NewResolveImport builds the use case. node resolves the roots that live on a node; it may be nil, and then such a root fails.
func NewResolveImport(roots outbound.WorkspaceRootPort, local outbound.NavigationPort, node outbound.RemoteNavigationPort) *ResolveImport {
	return &ResolveImport{roots: roots, local: local, node: node}
}

// Execute checks the file and the line, resolves the root of scope and returns the files the import resolves to.
func (u *ResolveImport) Execute(ctx context.Context, scope models.ProjectScope, file string, line int) (models.ImportResult, error) {
	if file == "" {
		return models.ImportResult{}, treeerrors.InvalidPath(file)
	}
	if err := models.ValidateRelative(file); err != nil {
		return models.ImportResult{}, err
	}
	if line < 1 {
		return models.ImportResult{}, treeerrors.InvalidRequest("la línea debe ser 1 o mayor")
	}
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.ImportResult{}, err
	}
	if root.NodeID != "" {
		if u.node == nil {
			return models.ImportResult{}, noNodeAccess()
		}
		return u.node.Imports(ctx, scope, file, line)
	}
	return u.local.Imports(ctx, root.Path, file, line)
}
