package outbound

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
)

// MergedRequestObserver is told, once the provider merged the merge or pull request of a task, so other modules (for
// example Jira) can react. The project is the provider path of the repository the request belongs to (`namespace/project`
// or `owner/repo`): a multi-project task merges one request per project, and the request IID alone does not tell them apart.
// The composition root provides it; its failures never undo the merge.
type MergedRequestObserver interface {
	MergeRequestMerged(ctx context.Context, taskID string, provider models.HostingProvider, project string, request models.MergeRequest) error
}
