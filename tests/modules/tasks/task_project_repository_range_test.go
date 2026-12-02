package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// RecordRange stores the range of a project and leaves its merged flag alone: an unmerged project stays unmerged, and a
// merged one keeps its flag. Writing the same range again changes nothing.
func TestTaskProjectsRecordRangeKeepsTheMergedFlag(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}, {WorkspaceID: f.second, BaseBranch: "develop"}}))
	rng := models.DiffRange{BaseSHA: "base-1", HeadSHA: "head-1"}

	require.NoError(t, f.repo.Projects.RecordRange(bg(), f.task.ID, f.first, rng))
	require.NoError(t, f.repo.Projects.RecordRange(bg(), f.task.ID, f.first, rng))
	require.NoError(t, f.repo.Projects.MarkMerged(bg(), f.task.ID, f.second, nil))
	require.NoError(t, f.repo.Projects.RecordRange(bg(), f.task.ID, f.second, rng))

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{
		{WorkspaceID: f.first, DiffRange: &rng},
		{WorkspaceID: f.second, BaseBranch: "develop", Merged: true, DiffRange: &rng},
	}, stored)
}

// RecordRange refuses a project the task does not have, and a task that does not exist, and changes nothing.
func TestTaskProjectsRecordRangeUnknownProjectAndTask(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))
	rng := models.DiffRange{BaseSHA: "base-1", HeadSHA: "head-1"}

	require.ErrorIs(t, f.repo.Projects.RecordRange(bg(), f.task.ID, f.third, rng), werrors.InvalidTaskProject(f.third))
	require.ErrorIs(t, f.repo.Projects.RecordRange(bg(), f.unknown, f.first, rng), werrors.InvalidTaskProject(f.first))

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first}}, stored)
}
