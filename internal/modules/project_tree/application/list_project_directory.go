//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// ListProjectDirectory lists one directory level of a workspace or task project. A root that lives on an irelay node is
// listed through the remote reader; a root on this PC through the local one.
type ListProjectDirectory struct {
	roots  outbound.WorkspaceRootPort
	reader outbound.DirectoryReaderPort
	remote outbound.RemoteDirectoryReaderPort
}

// NewListProjectDirectory builds the use case. remote may be nil when no node can be reached: a root that lives on a node
// then fails instead of being listed from this PC.
func NewListProjectDirectory(roots outbound.WorkspaceRootPort, reader outbound.DirectoryReaderPort, remote outbound.RemoteDirectoryReaderPort) *ListProjectDirectory {
	return &ListProjectDirectory{roots: roots, reader: reader, remote: remote}
}

// Execute resolves the project root, then lists relative (empty means the root).
func (u *ListProjectDirectory) Execute(ctx context.Context, scope models.ProjectScope, relative string) (models.ProjectDirectory, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.ProjectDirectory{}, err
	}
	contents, err := u.list(ctx, scope, root, relative)
	if err != nil {
		return models.ProjectDirectory{}, err
	}
	return models.ProjectDirectory{WorkspaceName: root.Name, Contents: contents}, nil
}

// list reads one level of a root. The relative path is checked here too, so an escaping path never reaches a node.
func (u *ListProjectDirectory) list(ctx context.Context, scope models.ProjectScope, root models.WorkspaceRoot, relative string) (models.DirectoryContents, error) {
	if root.NodeID == "" {
		return u.reader.List(ctx, root.Path, relative)
	}
	if err := models.ValidateRelative(relative); err != nil {
		return models.DirectoryContents{}, err
	}
	if u.remote == nil {
		return models.DirectoryContents{}, treeerrors.WorkspaceLookup("no hay acceso a los nodos")
	}
	return u.remote.List(ctx, scope, relative)
}
