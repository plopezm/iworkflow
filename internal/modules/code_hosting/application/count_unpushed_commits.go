//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// CountUnpushedCommits tells how many commits of the task branch origin does not have yet.
type CountUnpushedCommits struct {
	resolver *TaskProjectResolver
	remote   outbound.GitRemote
}

// NewCountUnpushedCommits builds the use case.
func NewCountUnpushedCommits(resolver *TaskProjectResolver, remote outbound.GitRemote) *CountUnpushedCommits {
	return &CountUnpushedCommits{resolver: resolver, remote: remote}
}

// ExecuteFor counts the unpushed commits of one repository of a multi-project task; an empty workspaceID is
// the primary one. known is false when origin has no copy of the branch yet.
func (u *CountUnpushedCommits) ExecuteFor(ctx context.Context, taskID string, workspaceID string) (int, bool, error) {
	resolved, err := u.resolver.ResolveFor(ctx, taskID, workspaceID)
	if err != nil {
		return 0, false, err
	}
	return u.remote.CommitsAhead(ctx, resolved.Source.RepoPath, resolved.Source.Branch)
}
