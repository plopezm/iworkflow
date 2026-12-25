package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
)

// BtwQuestionRepository keeps the btw questions of the tasks. A question is one turn of a conversation: it is stored when
// it is asked, as streaming, and ends once with its answer or its failure. Turns leave the store only with their task.
type BtwQuestionRepository interface {
	// Add stores a new turn. It fails when its task does not exist.
	Add(ctx context.Context, question models.StoredBtwQuestion) error
	// Finish ends a streaming turn with its status, answer and error. A turn that already ended is left as it is.
	Finish(ctx context.Context, questionID string, status models.BtwTurnStatus, answer string, errText string, endedAt time.Time) error
	// ListByTask returns the turns of the task, newest first.
	ListByTask(ctx context.Context, taskID models.TaskID) ([]models.StoredBtwQuestion, error)
	// ListByConversation returns the turns of one conversation of the task, oldest first. It is empty when there is none.
	ListByConversation(ctx context.Context, taskID models.TaskID, conversationID string) ([]models.StoredBtwQuestion, error)
	// FailStreaming ends every streaming turn as failed with the message, and returns how many it ended.
	FailStreaming(ctx context.Context, message string, endedAt time.Time) (int, error)
	// DeleteByTask deletes every turn of the task, the ended ones too. A task without questions is not an error.
	DeleteByTask(ctx context.Context, taskID models.TaskID) error
}
