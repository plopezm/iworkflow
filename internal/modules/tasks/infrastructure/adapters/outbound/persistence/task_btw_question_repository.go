//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence/gen"
)

// TaskBtwQuestionRepository stores the btw questions of the tasks. The database removes the rows with their task.
type TaskBtwQuestionRepository struct {
	db      *sql.DB
	queries *gen.Queries
}

var _ outbound.BtwQuestionRepository = (*TaskBtwQuestionRepository)(nil)

// NewTaskBtwQuestionRepository builds the repository on an open database.
func NewTaskBtwQuestionRepository(db *sql.DB) *TaskBtwQuestionRepository {
	return &TaskBtwQuestionRepository{db: db, queries: gen.New(db)}
}

// Add stores a new question. The foreign key refuses a question whose task does not exist.
func (r *TaskBtwQuestionRepository) Add(ctx context.Context, question models.StoredBtwQuestion) error {
	err := r.queries.InsertBtwQuestion(ctx, gen.InsertBtwQuestionParams{
		ID:             question.ID,
		TaskID:         question.TaskID.String(),
		ConversationID: question.ConversationID,
		Question:       question.Question,
		Status:         string(question.Status),
		AskedAt:        formatTimestamp(question.AskedAt),
	})
	if err != nil {
		return dbError(err)
	}
	return nil
}

// Finish ends a streaming question. A question that already ended, or that no longer exists, is left as it is.
func (r *TaskBtwQuestionRepository) Finish(ctx context.Context, questionID string, status models.BtwTurnStatus, answer string, errText string, endedAt time.Time) error {
	if status != models.BtwTurnDone && status != models.BtwTurnFailed {
		return werrors.Repository(fmt.Sprintf("estado de pregunta btw no final: %s", status))
	}
	var message *string
	if errText != "" {
		message = &errText
	}
	ended := formatTimestamp(endedAt)
	_, err := r.queries.FinishBtwQuestion(ctx, gen.FinishBtwQuestionParams{
		Status:  string(status),
		Answer:  answer,
		Error:   message,
		EndedAt: &ended,
		ID:      questionID,
	})
	if err != nil {
		return dbError(err)
	}
	return nil
}

// ListByTask returns the turns of the task, newest first.
func (r *TaskBtwQuestionRepository) ListByTask(ctx context.Context, taskID models.TaskID) ([]models.StoredBtwQuestion, error) {
	rows, err := r.queries.ListBtwQuestionsByTask(ctx, taskID.String())
	if err != nil {
		return nil, dbError(err)
	}
	questions := make([]models.StoredBtwQuestion, 0, len(rows))
	for _, row := range rows {
		question, err := btwQuestionFromRow(btwRowFields{
			ID: row.ID, TaskID: row.TaskID, ConversationID: row.ConversationID, Question: row.Question, Answer: row.Answer,
			Status: row.Status, Error: row.Error, AskedAt: row.AskedAt, EndedAt: row.EndedAt,
		})
		if err != nil {
			return nil, err
		}
		questions = append(questions, question)
	}
	return questions, nil
}

// ListByConversation returns the turns of one conversation of the task, oldest first. Another task's conversation is empty.
func (r *TaskBtwQuestionRepository) ListByConversation(ctx context.Context, taskID models.TaskID, conversationID string) ([]models.StoredBtwQuestion, error) {
	rows, err := r.queries.ListBtwQuestionsByConversation(ctx, gen.ListBtwQuestionsByConversationParams{
		TaskID:         taskID.String(),
		ConversationID: conversationID,
	})
	if err != nil {
		return nil, dbError(err)
	}
	turns := make([]models.StoredBtwQuestion, 0, len(rows))
	for _, row := range rows {
		turn, err := btwQuestionFromRow(btwRowFields{
			ID: row.ID, TaskID: row.TaskID, ConversationID: row.ConversationID, Question: row.Question, Answer: row.Answer,
			Status: row.Status, Error: row.Error, AskedAt: row.AskedAt, EndedAt: row.EndedAt,
		})
		if err != nil {
			return nil, err
		}
		turns = append(turns, turn)
	}
	return turns, nil
}

// FailStreaming ends every streaming question as failed with the message and returns how many it ended.
func (r *TaskBtwQuestionRepository) FailStreaming(ctx context.Context, message string, endedAt time.Time) (int, error) {
	ended := formatTimestamp(endedAt)
	failed, err := r.queries.FailStreamingBtwQuestions(ctx, gen.FailStreamingBtwQuestionsParams{
		Error:   &message,
		EndedAt: &ended,
	})
	if err != nil {
		return 0, dbError(err)
	}
	return int(failed), nil
}

// DeleteByTask deletes every question of the task. The questions of other tasks stay.
func (r *TaskBtwQuestionRepository) DeleteByTask(ctx context.Context, taskID models.TaskID) error {
	if err := r.queries.DeleteBtwQuestionsByTask(ctx, taskID.String()); err != nil {
		return dbError(err)
	}
	return nil
}

// btwRowFields is the content of a stored turn, whichever query read it.
type btwRowFields struct {
	ID             string
	TaskID         string
	ConversationID string
	Question       string
	Answer         string
	Status         string
	Error          *string
	AskedAt        string
	EndedAt        *string
}

// btwQuestionFromRow maps a stored row to the domain. Malformed stored data is a repository error.
func btwQuestionFromRow(row btwRowFields) (models.StoredBtwQuestion, error) {
	taskUUID, err := uuid.Parse(row.TaskID)
	if err != nil {
		return models.StoredBtwQuestion{}, werrors.Repository(fmt.Sprintf("identificador de tarea inválido en pregunta btw: %s", row.TaskID))
	}
	status, err := btwStatusFromColumn(row.Status)
	if err != nil {
		return models.StoredBtwQuestion{}, err
	}
	askedAt, err := parseTimestamp(row.AskedAt)
	if err != nil {
		return models.StoredBtwQuestion{}, werrors.Repository(err.Error())
	}
	question := models.StoredBtwQuestion{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		TaskID:         models.TaskIDFromUUID(taskUUID),
		Question:       row.Question,
		Answer:         row.Answer,
		Status:         status,
		AskedAt:        askedAt,
	}
	if row.Error != nil {
		question.Error = *row.Error
	}
	if row.EndedAt != nil {
		endedAt, err := parseTimestamp(*row.EndedAt)
		if err != nil {
			return models.StoredBtwQuestion{}, werrors.Repository(err.Error())
		}
		question.EndedAt = &endedAt
	}
	return question, nil
}

// btwStatusFromColumn accepts the three statuses the schema allows.
func btwStatusFromColumn(stored string) (models.BtwTurnStatus, error) {
	switch status := models.BtwTurnStatus(stored); status {
	case models.BtwTurnStreaming, models.BtwTurnDone, models.BtwTurnFailed:
		return status, nil
	default:
		return "", werrors.Repository(fmt.Sprintf("estado de pregunta btw inválido: %s", stored))
	}
}
