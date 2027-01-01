//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// FindDefinitions answers a go-to-definition: the declarations whose name is exactly the clicked word, ranked for the file the
// word was clicked in. A root on a node is asked of the node; any other root is asked of this PC's index.
type FindDefinitions struct {
	roots outbound.WorkspaceRootPort
	local outbound.NavigationPort
	node  outbound.RemoteNavigationPort
}

// NewFindDefinitions builds the use case. node answers the roots that live on a node; it may be nil, and then such a root fails.
func NewFindDefinitions(roots outbound.WorkspaceRootPort, local outbound.NavigationPort, node outbound.RemoteNavigationPort) *FindDefinitions {
	return &FindDefinitions{roots: roots, local: local, node: node}
}

// Execute checks the name and the file, resolves the root of scope and returns the ranked candidates. file is the path of the
// file the name was clicked in, relative to the root, or empty.
func (u *FindDefinitions) Execute(ctx context.Context, scope models.ProjectScope, name string, file string) (models.DefinitionResult, error) {
	clean, err := models.NavigationName(name)
	if err != nil {
		return models.DefinitionResult{}, err
	}
	if err := models.ValidateRelative(file); err != nil {
		return models.DefinitionResult{}, err
	}
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.DefinitionResult{}, err
	}
	if root.NodeID != "" {
		if u.node == nil {
			return models.DefinitionResult{}, noNodeAccess()
		}
		return u.node.Definitions(ctx, scope, clean, file)
	}
	return u.local.Definitions(ctx, root.Path, clean, file)
}
