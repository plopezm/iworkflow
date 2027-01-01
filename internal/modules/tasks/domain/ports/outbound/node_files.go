package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// NodeFiles reads and overwrites the text files of a task worktree that lives on an irelay node. The worktree is the path
// the master stores; the adapter sends it to the node as its folder. The node confines every file to the worktree.
type NodeFiles interface {
	// ReadFile returns the UTF-8 text of rel in worktree on the node nodeID.
	ReadFile(ctx context.Context, nodeID string, worktree string, rel string) (models.TaskFileContent, error)
	// WriteFile overwrites the existing file rel with content, checked against version and overwrite as a local save is. A
	// file that changed on the node is refused with the file conflict carrying the version on the node, and nothing is written.
	WriteFile(ctx context.Context, nodeID string, worktree string, rel string, content string, version string, overwrite string) error
}
