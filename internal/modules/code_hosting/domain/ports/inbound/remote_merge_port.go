// Package inbound holds the contracts this module offers to other modules.
package inbound

import "context"

// RemoteMergeOutcome is the result of integrating a task through its remote merge request.
type RemoteMergeOutcome uint8

const (
	// RemoteMergeMerged means the open merge request of the task branch was merged on the provider.
	RemoteMergeMerged RemoteMergeOutcome = iota + 1
	// RemoteMergeNoOpenRequest means there is nothing to merge remotely: the task is integrated
	// locally instead (no open request, or no remote provider for the task).
	RemoteMergeNoOpenRequest
	// RemoteMergeAlreadyMerged means the merge request of the task branch already carries the whole branch,
	// merged or still open: nothing is merged or pushed, an open request stays open, and the task must not
	// be integrated locally, because that would conflict with the merge on the provider.
	RemoteMergeAlreadyMerged
	// RemoteMergeBranchDiffers is only reported by the preview: a request exists, open or merged, but the task
	// branch has commits it does not carry. The merge cleans up without pushing them, so they are lost.
	RemoteMergeBranchDiffers
)

// RemoteMergePort integrates a task through its remote merge request. The tasks module consumes it
// through its own outbound port, which the composition root adapts.
type RemoteMergePort interface {
	// MergeOpenRequest pushes the pending commits of the task branch to the open merge request and
	// merges it remotely.
	MergeOpenRequest(ctx context.Context, taskID string) (RemoteMergeOutcome, error)
	// PreviewMergeOpenRequest reports the outcome MergeOpenRequest would have, without pushing or merging anything.
	PreviewMergeOpenRequest(ctx context.Context, taskID string) (RemoteMergeOutcome, error)
	// MergeOpenRequestFor is MergeOpenRequest for one repository of a multi-project task, given by its workspace.
	MergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (RemoteMergeOutcome, error)
	// PreviewMergeOpenRequestFor is PreviewMergeOpenRequest for one repository of a multi-project task.
	PreviewMergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (RemoteMergeOutcome, error)
}
