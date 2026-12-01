package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// ClearDiffRange drops the stored range of a merged task and keeps it merged: the range is gone, the status is not.
func TestClearDiffRangeDropsTheRangeAndKeepsTheTaskMerged(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, "/repos/a")
	merged := newTask(t, workspaceID, "uno", models.StatusMerged)
	insertTask(t, repo, merged)
	require.NoError(t, repo.Tasks.RecordDiffRange(bg(), merged.ID, models.DiffRange{BaseSHA: "aaa", HeadSHA: "bbb"}))

	require.NoError(t, repo.Tasks.ClearDiffRange(bg(), merged.ID))

	stored := found(t, repo, merged.ID)
	assert.Nil(t, stored.DiffRange)
	assert.Equal(t, models.StatusMerged, stored.Status)
}

// Like RecordDiffRange, clearing the range of a task that does not exist does not fail.
func TestClearDiffRangeOfAnUnknownTaskDoesNotFail(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	require.NoError(t, repo.Tasks.ClearDiffRange(bg(), newTaskID(t)))
}

// ClearRange drops the range of a project and leaves its merged flag alone: a merged project stays merged, an unmerged
// one stays unmerged.
func TestTaskProjectsClearRangeKeepsTheMergedFlag(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}, {WorkspaceID: f.second, BaseBranch: "develop"}}))
	rng := models.DiffRange{BaseSHA: "base-1", HeadSHA: "head-1"}
	require.NoError(t, f.repo.Projects.RecordRange(bg(), f.task.ID, f.first, rng))
	require.NoError(t, f.repo.Projects.MarkMerged(bg(), f.task.ID, f.second, &rng))

	require.NoError(t, f.repo.Projects.ClearRange(bg(), f.task.ID, f.first))
	require.NoError(t, f.repo.Projects.ClearRange(bg(), f.task.ID, f.second))

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{
		{WorkspaceID: f.first},
		{WorkspaceID: f.second, BaseBranch: "develop", Merged: true},
	}, stored)
}

// ClearRange refuses a project the task does not have, and a task that does not exist, and changes nothing.
func TestTaskProjectsClearRangeUnknownProjectAndTask(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))
	rng := models.DiffRange{BaseSHA: "base-1", HeadSHA: "head-1"}
	require.NoError(t, f.repo.Projects.RecordRange(bg(), f.task.ID, f.first, rng))

	require.ErrorIs(t, f.repo.Projects.ClearRange(bg(), f.task.ID, f.third), werrors.InvalidTaskProject(f.third))
	require.ErrorIs(t, f.repo.Projects.ClearRange(bg(), f.unknown, f.first), werrors.InvalidTaskProject(f.first))

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first, DiffRange: &rng}}, stored)
}
