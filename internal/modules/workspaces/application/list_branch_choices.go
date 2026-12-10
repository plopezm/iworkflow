package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/workspaces/domain/ports/outbound"
)

// ListBranchChoices lists the branches a repository offers as the base branch of a workspace, so the forms can pick one
// (a remote-tracking branch such as "origin/develop" included) instead of typing it.
type ListBranchChoices struct {
	git outbound.GitRepository
}

// NewListBranchChoices builds the use case over the git port.
func NewListBranchChoices(git outbound.GitRepository) *ListBranchChoices {
	return &ListBranchChoices{git: git}
}

// BranchChoices is the answer of ListBranchChoices.
type BranchChoices struct {
	// Branches are the local branches followed by the remote-tracking ones.
	Branches []string
	// RefreshErr is why the remotes could not be fetched. The branches already known are listed anyway.
	RefreshErr error
}

// Execute lists the branches of the repository that contains path. With refresh set it fetches the remotes first; a failed
// fetch is reported in RefreshErr and never hides the branches already known. A path that is not a repository fails.
func (u *ListBranchChoices) Execute(ctx context.Context, path string, refresh bool) (BranchChoices, error) {
	info, err := u.git.Inspect(ctx, path)
	if err != nil {
		return BranchChoices{}, fmt.Errorf("inspect repository: %w", err)
	}
	var choices BranchChoices
	if refresh {
		choices.RefreshErr = u.git.RefreshRemotes(ctx, info.Root)
	}
	choices.Branches, err = u.git.ListBranches(ctx, info.Root)
	if err != nil {
		return BranchChoices{}, fmt.Errorf("list branches: %w", err)
	}
	return choices, nil
}
