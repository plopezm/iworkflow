package tasks_test

import (
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/modules/tasks/domain/models"
)

// Replace stores the projects with their base branch in the given order; a second Replace swaps the whole list.
func TestTaskProjectsReplaceStoresInOrderAndOverwrites(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.second, BaseBranch: "develop"}, {WorkspaceID: f.first}}))
	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.second, BaseBranch: "develop"}, {WorkspaceID: f.first}}, stored)

	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.third}}))
	stored, err = f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.third}}, stored)
}

// A task without projects lists none, and an unknown workspace changes nothing.
func TestTaskProjectsEmptyAndUnknownWorkspace(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)

	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))
	require.Error(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.second}, {WorkspaceID: "no-existe"}}))
	stored, err = f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first}}, stored)
}

// Deleting the task removes its projects (ON DELETE CASCADE).
func TestTaskProjectsAreDeletedWithTheTask(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))

	_, err := f.repo.DB.ExecContext(bg(), "DELETE FROM tasks WHERE id = ?", f.task.ID.String())
	require.NoError(t, err)

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// MarkMerged stores the merge and the range of one project, leaves the others untouched, and can run again.
func TestTaskProjectsMarkMergedStoresTheRangeAndIsIdempotent(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}, {WorkspaceID: f.second, BaseBranch: "develop"}}))
	rng := models.DiffRange{BaseSHA: "base-1", HeadSHA: "head-1"}

	require.NoError(t, f.repo.Projects.MarkMerged(bg(), f.task.ID, f.second, &rng))
	require.NoError(t, f.repo.Projects.MarkMerged(bg(), f.task.ID, f.second, &rng))

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{
		{WorkspaceID: f.first},
		{WorkspaceID: f.second, BaseBranch: "develop", Merged: true, DiffRange: &rng},
	}, stored)
}

// A merged project without a captured range keeps none. A project the task does not have is refused and changes nothing.
func TestTaskProjectsMarkMergedWithoutRangeAndUnknownProject(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))

	require.NoError(t, f.repo.Projects.MarkMerged(bg(), f.task.ID, f.first, nil))
	require.Error(t, f.repo.Projects.MarkMerged(bg(), f.task.ID, f.third, nil))

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first, Merged: true}}, stored)
}

const createTaskProjectsVersion = 20261201100000

// projectRows returns the workspace IDs of the projects stored for the task, read straight from the table.
func projectRows(t *testing.T, handle *sql.DB, taskID models.TaskID) []string {
	t.Helper()
	rows, err := handle.Query("SELECT workspace_id FROM task_projects WHERE task_id = ? ORDER BY position", taskID.String())
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}

// The merge columns are added by the migration and removed by its Down step, keeping the rows of the table.
func TestTaskProjectsMergeStateMigrationUpAndDown(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first, BaseBranch: "develop"}}))
	provider := gooseProvider(t, f.repo.DB)

	// Only the merge migration is reverted: the version below is the one that creates task_projects.
	_, err := provider.DownTo(bg(), createTaskProjectsVersion)
	require.NoError(t, err)
	assert.Equal(t, []string{"task_id", "workspace_id", "position", "base_branch"}, tableColumns(t, f.repo.DB, "task_projects"))
	assert.Equal(t, []string{f.first}, projectRows(t, f.repo.DB, f.task.ID))

	_, err = provider.Up(bg())
	require.NoError(t, err)
	assert.Equal(t, []string{"task_id", "workspace_id", "position", "base_branch", "merged", "base_sha", "head_sha"}, tableColumns(t, f.repo.DB, "task_projects"))
	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first, BaseBranch: "develop"}}, stored)
}

// gooseProvider runs the embedded migrations over the database, so a test can step through them.
func gooseProvider(t *testing.T, handle *sql.DB) *goose.Provider {
	t.Helper()
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	return provider
}

// tableColumns returns the column names of the table, in declaration order.
func tableColumns(t *testing.T, handle *sql.DB, table string) []string {
	t.Helper()
	rows, err := handle.Query("SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var columns []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		columns = append(columns, name)
	}
	require.NoError(t, rows.Err())
	return columns
}
