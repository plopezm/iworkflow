//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// ReadProjectFileBase reads a project file as it is at git HEAD: the baseline for the editor
// change bars.
type ReadProjectFileBase struct {
	roots  outbound.WorkspaceRootPort
	git    outbound.GitStatusPort
	remote outbound.RemoteFilePort
}

// NewReadProjectFileBase builds the use case. remote answers the HEAD content of a task on an irelay node; it may be nil.
func NewReadProjectFileBase(roots outbound.WorkspaceRootPort, git outbound.GitStatusPort, remote outbound.RemoteFilePort) *ReadProjectFileBase {
	return &ReadProjectFileBase{roots: roots, git: git, remote: remote}
}

// Execute resolves the project root, then returns the HEAD content of relative, or nil when git
// does not know the file. The root itself has no content, so a node root answers nil for it without asking the node.
func (u *ReadProjectFileBase) Execute(ctx context.Context, scope models.ProjectScope, relative string) (*string, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return nil, err
	}
	if root.NodeID != "" {
		if relative == "" {
			return nil, nil //nolint:nilnil // the root has no committed content, which is the answer git gives for a folder
		}
		if err := validateNodeFile(relative); err != nil {
			return nil, err
		}
		if u.remote == nil {
			return nil, noNodeAccess()
		}
		return u.remote.BaseContent(ctx, scope, relative)
	}
	return u.git.BaseContent(ctx, root.Path, relative)
}
