package persistence

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence/gen"
)

// TaskAgentSessionRepository stores the claude session of each task. The database removes the row with its task.
type TaskAgentSessionRepository struct {
	queries *gen.Queries
}

var _ outbound.TaskAgentSessions = (*TaskAgentSessionRepository)(nil)

// NewTaskAgentSessionRepository builds the repository on an open database.
func NewTaskAgentSessionRepository(db *sql.DB) *TaskAgentSessionRepository {
	return &TaskAgentSessionRepository{queries: gen.New(db)}
}

// Set stores sessionID as the session of the task, replacing the one it had.
func (r *TaskAgentSessionRepository) Set(ctx context.Context, id models.TaskID, sessionID string, at time.Time) error {
	err := r.queries.UpsertTaskAgentSession(ctx, gen.UpsertTaskAgentSessionParams{
		TaskID:    id.String(),
		SessionID: sessionID,
		UpdatedAt: formatTimestamp(at),
	})
	if err != nil {
		return dbError(err)
	}
	return nil
}

// Find returns the session of the task, and false when none is stored.
func (r *TaskAgentSessionRepository) Find(ctx context.Context, id models.TaskID) (string, bool, error) {
	sessionID, err := r.queries.GetTaskAgentSession(ctx, id.String())
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, dbError(err)
	}
	return sessionID, true, nil
}

// Clear forgets the session of the task. Clearing a task without one does nothing.
func (r *TaskAgentSessionRepository) Clear(ctx context.Context, id models.TaskID) error {
	if err := r.queries.DeleteTaskAgentSession(ctx, id.String()); err != nil {
		return dbError(err)
	}
	return nil
}
