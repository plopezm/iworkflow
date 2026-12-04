//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package persistence

import (
	"context"
	"database/sql"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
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
		return replaceTaskProjects(ctx, queries, taskID, projects)
	})
}

// replaceTaskProjects swaps the projects of the task inside a transaction the caller owns.
func replaceTaskProjects(ctx context.Context, queries *gen.Queries, taskID models.TaskID, projects []models.TaskProject) error {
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
}

// MarkMerged flags the project as merged and stores its range (both SHAs, or none when rng is nil). A project the
// task does not have is refused, and nothing changes.
func (r *TaskProjectRepository) MarkMerged(ctx context.Context, taskID models.TaskID, workspaceID string, rng *models.DiffRange) error {
	params := gen.MarkTaskProjectMergedParams{TaskID: taskID.String(), WorkspaceID: workspaceID}
	if rng != nil {
		params.BaseSha = sql.NullString{String: rng.BaseSHA, Valid: true}
		params.HeadSha = sql.NullString{String: rng.HeadSHA, Valid: true}
	}
	updated, err := r.queries.MarkTaskProjectMerged(ctx, params)
	if err != nil {
		return dbError(err)
	}
	if updated == 0 {
		return werrors.InvalidTaskProject(workspaceID)
	}
	return nil
}

// RecordRange stores the commit range of the project and leaves its merged flag alone. A project the task does not have
// is refused, and nothing changes.
func (r *TaskProjectRepository) RecordRange(ctx context.Context, taskID models.TaskID, workspaceID string, rng models.DiffRange) error {
	updated, err := r.queries.SetTaskProjectRange(ctx, gen.SetTaskProjectRangeParams{
		BaseSha:     sql.NullString{String: rng.BaseSHA, Valid: true},
		HeadSha:     sql.NullString{String: rng.HeadSHA, Valid: true},
		TaskID:      taskID.String(),
		WorkspaceID: workspaceID,
	})
	if err != nil {
		return dbError(err)
	}
	if updated == 0 {
		return werrors.InvalidTaskProject(workspaceID)
	}
	return nil
}

// ClearRange drops the commit range of the project and leaves its merged flag alone. A project the task does not have
// is refused, and nothing changes.
func (r *TaskProjectRepository) ClearRange(ctx context.Context, taskID models.TaskID, workspaceID string) error {
	updated, err := r.queries.ClearTaskProjectRange(ctx, gen.ClearTaskProjectRangeParams{TaskID: taskID.String(), WorkspaceID: workspaceID})
	if err != nil {
		return dbError(err)
	}
	if updated == 0 {
		return werrors.InvalidTaskProject(workspaceID)
	}
	return nil
}

// ListByTask returns the projects of the task in the stored order.
func (r *TaskProjectRepository) ListByTask(ctx context.Context, taskID models.TaskID) ([]models.TaskProject, error) {
	rows, err := r.queries.ListTaskProjects(ctx, taskID.String())
	if err != nil {
		return nil, dbError(err)
	}
	projects := make([]models.TaskProject, 0, len(rows))
	for _, row := range rows {
		project := models.TaskProject{WorkspaceID: row.WorkspaceID, BaseBranch: row.BaseBranch, Merged: row.Merged != 0}
		if row.BaseSha.Valid && row.HeadSha.Valid {
			project.DiffRange = &models.DiffRange{BaseSHA: row.BaseSha.String, HeadSHA: row.HeadSha.String}
		}
		projects = append(projects, project)
	}
	return projects, nil
}
