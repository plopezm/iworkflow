package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// WorkspaceLookup is the read-only access to workspaces the tasks module needs. It is consumer-side:
// the composition root implements it with the workspaces module, so tasks never imports workspaces.
type WorkspaceLookup interface {
	// Find returns nil and no error when the workspace does not exist.
	Find(ctx context.Context, workspaceID string) (*models.WorkspaceRef, error)
	// List returns every workspace.
	List(ctx context.Context) ([]models.WorkspaceRef, error)
}

// LaunchSettings resolves the launch options (orchestrator model) for a launch in cwd, from the global
// settings of the agent_settings module and optional task-specific overrides. Consumer-side: implemented in the composition root.
type LaunchSettings interface {
	Prepare(ctx context.Context, cwd string, agent models.TaskAgentOptions) (models.LaunchOptions, error)
}

// TaskEventPublisher broadcasts task events to the live observers. Publishing does not fail.
type TaskEventPublisher interface {
	Publish(event models.TaskEvent)
}

// RemoteMergeOutcome is the result of integrating a task through its remote merge request.
type RemoteMergeOutcome uint8

// Remote merge outcomes.
const (
	// RemoteMerged means the open remote merge request was merged by the provider.
	RemoteMerged RemoteMergeOutcome = iota + 1
	// RemoteNoOpenRequest means the task has no open merge request (or no provider): it is integrated locally.
	RemoteNoOpenRequest
	// RemoteAlreadyMerged means the merge request already carries the whole task branch, merged or still open: the
	// local merge is skipped (it would conflict with the remote one) and only the worktree is cleaned up.
	RemoteAlreadyMerged
	// RemoteBranchDiffers is only reported by the preview: a merge request exists but the task branch has commits it
	// does not carry. The merge only cleans up and those commits are lost.
	RemoteBranchDiffers
)

// RemoteMerge integrates a task through the repository provider (GitHub or GitLab) instead of locally.
// Consumer-side, slice E. Implemented in the composition root with the code_hosting module.
type RemoteMerge interface {
	// MergeOpenRequest pushes the pending changes of the branch to its open merge request and merges it remotely.
	MergeOpenRequest(ctx context.Context, taskID string) (RemoteMergeOutcome, error)
	// PreviewMergeOpenRequest reports the outcome MergeOpenRequest would have, without pushing or merging anything.
	PreviewMergeOpenRequest(ctx context.Context, taskID string) (RemoteMergeOutcome, error)
	// MergeOpenRequestFor is MergeOpenRequest for one repository of a multi-project task, given by its workspace.
	MergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (RemoteMergeOutcome, error)
	// PreviewMergeOpenRequestFor is PreviewMergeOpenRequest for one repository of a multi-project task.
	PreviewMergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (RemoteMergeOutcome, error)
}
