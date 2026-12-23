package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
)

// BtwQuestionRepository keeps the btw questions of the tasks. A question is stored when it is asked, as streaming, and
// ends once with its answer or its failure. Questions leave the store only with their task.
type BtwQuestionRepository interface {
	// Add stores a new question. It fails when its task does not exist.
	Add(ctx context.Context, question models.StoredBtwQuestion) error
	// Finish ends a streaming question with its status, answer and error. A question that already ended is left as it is.
	Finish(ctx context.Context, questionID string, status models.BtwTurnStatus, answer string, errText string, endedAt time.Time) error
	// ListByTask returns the questions of the task, newest first.
	ListByTask(ctx context.Context, taskID models.TaskID) ([]models.StoredBtwQuestion, error)
	// Find returns the question with the id, or nil when there is none.
	Find(ctx context.Context, questionID string) (*models.StoredBtwQuestion, error)
	// FailStreaming ends every streaming question as failed with the message, and returns how many it ended.
	FailStreaming(ctx context.Context, message string, endedAt time.Time) (int, error)
	// DeleteByTask deletes every question of the task, the ended ones too. A task without questions is not an error.
	DeleteByTask(ctx context.Context, taskID models.TaskID) error
}
