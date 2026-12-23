//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// ListProjectGitChanges lists the paths of a project that differ from git HEAD.
type ListProjectGitChanges struct {
	roots  outbound.WorkspaceRootPort
	git    outbound.GitStatusPort
	remote outbound.RemoteGitPort
}

// NewListProjectGitChanges builds the use case. remote lists the changes of a task on an irelay node; it may be nil.
func NewListProjectGitChanges(roots outbound.WorkspaceRootPort, git outbound.GitStatusPort, remote outbound.RemoteGitPort) *ListProjectGitChanges {
	return &ListProjectGitChanges{roots: roots, git: git, remote: remote}
}

// Execute resolves the project root, then asks git for its changes. A root on a node is asked of the node.
func (u *ListProjectGitChanges) Execute(ctx context.Context, scope models.ProjectScope) ([]models.GitChange, error) {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return nil, err
	}
	if root.NodeID != "" {
		if u.remote == nil {
			return nil, noNodeAccess()
		}
		return u.remote.Changes(ctx, scope)
	}
	return u.git.Changes(ctx, root.Path)
}
