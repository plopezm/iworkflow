package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// PreviewMerge tells what the merge action of a task will do, so its button can say it.
type PreviewMerge struct {
	lifecycle *TaskLifecycle
	remote    outbound.RemoteMerge
}

// NewPreviewMerge builds the use case. The remote merge is optional: nil means the task always integrates locally.
func NewPreviewMerge(lifecycle *TaskLifecycle, remote outbound.RemoteMerge) *PreviewMerge {
	return &PreviewMerge{lifecycle: lifecycle, remote: remote}
}

// MergePreviewResult is what the merge action of a task will do.
type MergePreviewResult struct {
	// CleanupOnly is true when a merge request exists on the provider: no merge runs and only the worktree is removed.
	CleanupOnly bool
	// BranchDiffers is true when, besides, the task branch has commits the merge request does not carry: they are lost.
	BranchDiffers bool
}

// Execute reports whether merging the task only cleans up because a merge request, merged or still open, exists, and
// whether the branch holds commits that request does not carry. A task that cannot be merged, or whose provider cannot
// be read, reports neither: the action then keeps its merge label.
func (u *PreviewMerge) Execute(ctx context.Context, id models.TaskID) (MergePreviewResult, error) {
	if u.remote == nil {
		return MergePreviewResult{}, nil
	}
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return MergePreviewResult{}, err
	}
	if !task.Status.CanMerge() {
		return MergePreviewResult{}, nil
	}
	repos, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return MergePreviewResult{}, fmt.Errorf("repositories of the task: %w", err)
	}
	if container {
		return u.previewContainer(ctx, id, repos)
	}
	outcome, err := u.remote.PreviewMergeOpenRequest(ctx, id.String())
	if err != nil {
		return MergePreviewResult{}, fmt.Errorf("preview the merge of the task: %w", err)
	}
	return MergePreviewResult{
		CleanupOnly:   outcome == outbound.RemoteAlreadyMerged || outcome == outbound.RemoteBranchDiffers,
		BranchDiffers: outcome == outbound.RemoteBranchDiffers,
	}, nil
}

// previewContainer is Execute for a multi-project task, which integrates each repository on its own: the merge only
// cleans up when EVERY repository still to integrate has a request on the provider, because one without it still needs
// a local merge. Extra repositories already merged are not asked. The branch differs when any repository says so.
func (u *PreviewMerge) previewContainer(ctx context.Context, id models.TaskID, repos []TaskRepo) (MergePreviewResult, error) {
	extras, err := u.lifecycle.extraProjects(ctx, id)
	if err != nil {
		return MergePreviewResult{}, fmt.Errorf("projects of the task: %w", err)
	}
	merged := make(map[string]bool, len(extras))
	for _, project := range extras {
		merged[project.WorkspaceID] = project.Merged
	}
	pending := 0
	cleanups := 0
	differs := false
	for index, repo := range repos {
		if index > 0 && merged[repo.WorkspaceID] {
			continue
		}
		pending++
		outcome, err := u.remote.PreviewMergeOpenRequestFor(ctx, id.String(), repo.WorkspaceID)
		if err != nil {
			return MergePreviewResult{}, fmt.Errorf("preview the merge of the task: %w", err)
		}
		if outcome == outbound.RemoteAlreadyMerged || outcome == outbound.RemoteBranchDiffers {
			cleanups++
		}
		differs = differs || outcome == outbound.RemoteBranchDiffers
	}
	return MergePreviewResult{CleanupOnly: pending > 0 && cleanups == pending, BranchDiffers: differs}, nil
}
