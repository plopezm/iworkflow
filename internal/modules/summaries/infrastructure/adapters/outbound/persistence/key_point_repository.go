// Package persistence stores the key points of the tasks in SQLite, through the queries of the summaries module.
package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence/gen"
)

// timestampLayout is the text form of the timestamps of the tasks tables ("YYYY-MM-DD HH:MM:SS" plus the fraction
// when it is not zero), so the key points read like the rest of the database.
const timestampLayout = "2006-01-02 15:04:05.999999999"

// KeyPointRepository is the SQLite implementation of the key point store.
type KeyPointRepository struct {
	queries *gen.Queries
}

var _ outbound.KeyPointStore = (*KeyPointRepository)(nil)

// NewKeyPointRepository builds the repository over the database of the application.
func NewKeyPointRepository(db *sql.DB) *KeyPointRepository {
	return &KeyPointRepository{queries: gen.New(db)}
}

// Save replaces the key points of the task. The task must exist: the points are deleted with it.
func (r *KeyPointRepository) Save(ctx context.Context, taskID string, points string, at time.Time) error {
	err := r.queries.UpsertKeyPoints(ctx, gen.UpsertKeyPointsParams{
		TaskID:    taskID,
		Points:    points,
		UpdatedAt: at.UTC().Format(timestampLayout),
	})
	if err != nil {
		return fmt.Errorf("save the key points of task %s: %w", taskID, err)
	}
	return nil
}

// Delete removes the key points of the task. Deleting nothing is not an error.
func (r *KeyPointRepository) Delete(ctx context.Context, taskID string) error {
	if err := r.queries.DeleteKeyPoints(ctx, taskID); err != nil {
		return fmt.Errorf("delete the key points of task %s: %w", taskID, err)
	}
	return nil
}

// Get returns the key points of the task. A task without saved points is not found, with no error.
func (r *KeyPointRepository) Get(ctx context.Context, taskID string) (string, bool, error) {
	points, err := r.queries.GetKeyPoints(ctx, taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the key points of task %s: %w", taskID, err)
	}
	return points, true, nil
}
