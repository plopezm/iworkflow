package outbound

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
)

// MergedRequestObserver is told, once the provider merged the merge or pull request of a task, so other modules (for
// example Jira) can react. The composition root provides it; its failures never undo the merge.
type MergedRequestObserver interface {
	MergeRequestMerged(ctx context.Context, taskID string, provider models.HostingProvider, request models.MergeRequest) error
}
