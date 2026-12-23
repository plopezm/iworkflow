//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// ReadProjectFile reads one text file of a workspace or task project.
type ReadProjectFile struct {
	roots  outbound.WorkspaceRootPort
	files  outbound.FileStorePort
	remote outbound.RemoteFilePort
}

// NewReadProjectFile builds the use case. remote reads the files of a task on an irelay node; it may be nil, and then a
// node root fails instead of being read from this PC.
func NewReadProjectFile(roots outbound.WorkspaceRootPort, files outbound.FileStorePort, remote outbound.RemoteFilePort) *ReadProjectFile {
	return &ReadProjectFile{roots: roots, files: files, remote: remote}
}

// Execute resolves the project root, then reads relative. A root on a node is read through the node.
func (u *ReadProjectFile) Execute(ctx context.Context, scope models.ProjectScope, relative string) (models.ProjectFile, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return models.ProjectFile{}, err
	}
	if root.NodeID != "" {
		if err := validateNodeFile(relative); err != nil {
			return models.ProjectFile{}, err
		}
		if u.remote == nil {
			return models.ProjectFile{}, noNodeAccess()
		}
		return u.remote.ReadFile(ctx, scope, relative)
	}
	return u.files.Read(ctx, root.Path, relative)
}
