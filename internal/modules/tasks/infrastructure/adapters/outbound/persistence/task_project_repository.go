//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package persistence

import (
	"context"
	"database/sql"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence/gen"
)

// TaskProjectRepository stores the additional editable projects of a task. Replace runs in one BEGIN IMMEDIATE
// transaction, so a reader never sees a half-written list.
type TaskProjectRepository struct {
	db      *sql.DB
	queries *gen.Queries
}

var _ outbound.TaskProjectRepository = (*TaskProjectRepository)(nil)

// NewTaskProjectRepository builds the repository on an open database.
func NewTaskProjectRepository(db *sql.DB) *TaskProjectRepository {
	return &TaskProjectRepository{db: db, queries: gen.New(db)}
}

// Replace swaps the projects of the task for the given ones, keeping their order.
func (r *TaskProjectRepository) Replace(ctx context.Context, taskID models.TaskID, projects []models.TaskProject) error {
	return withImmediateTx(ctx, r.db, func(queries *gen.Queries) error {
		if err := queries.DeleteTaskProjects(ctx, taskID.String()); err != nil {
			return dbError(err)
		}
		for index, project := range projects {
			err := queries.InsertTaskProject(ctx, gen.InsertTaskProjectParams{
				TaskID:      taskID.String(),
				WorkspaceID: project.WorkspaceID,
				Position:    int64(index),
				BaseBranch:  project.BaseBranch,
			})
			if err != nil {
				return dbError(err)
			}
		}
		return nil
	})
}

// ListByTask returns the projects of the task in the stored order.
func (r *TaskProjectRepository) ListByTask(ctx context.Context, taskID models.TaskID) ([]models.TaskProject, error) {
	rows, err := r.queries.ListTaskProjects(ctx, taskID.String())
	if err != nil {
		return nil, dbError(err)
	}
	projects := make([]models.TaskProject, 0, len(rows))
	for _, row := range rows {
		projects = append(projects, models.TaskProject{WorkspaceID: row.WorkspaceID, BaseBranch: row.BaseBranch})
	}
	return projects, nil
}
