package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// BtwRuntime answers a read-only side question about the context of a task. It forks the session of the agent
// into a throwaway child: the main conversation is never written, and the child cannot edit files.
type BtwRuntime interface {
	// Ask forks the session of the task in cwd and sends the question to the fork. Events reach sink in order and
	// the last one is terminal (BtwDone or BtwFailed). It blocks until the fork ends or ctx is cancelled, which
	// stops the child process.
	Ask(ctx context.Context, taskID models.TaskID, cwd string, question models.BtwQuestion, sink func(models.BtwEvent)) error
}
