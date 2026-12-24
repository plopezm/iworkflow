package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// BtwRuntime answers a read-only side question about the context of a task. It forks the session of the agent
// into a throwaway child: the main conversation is never written, and the child cannot edit files.
type BtwRuntime interface {
	// Ask forks the session of the task in cwd and sends the question to the fork. sessionRef is the session the task's
	// main agent reported; when it is empty, the fork continues the latest session of the folder. Events reach sink in
	// order and the last one is terminal (BtwDone or BtwFailed). It blocks until the fork ends or ctx is cancelled,
	// which stops the child process. When the resumed session no longer exists and the fork streamed nothing, it returns
	// ErrBtwSessionGone without a terminal event, so the caller can forget the session and ask again.
	Ask(ctx context.Context, taskID models.TaskID, cwd string, sessionRef string, question models.BtwQuestion, sink func(models.BtwEvent)) error
}
