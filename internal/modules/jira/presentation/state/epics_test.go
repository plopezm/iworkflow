package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/jira/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/jira/presentation/state"
)

func TestParseBoardModeDefaultsToEpics(t *testing.T) {
	assert.Equal(t, state.BoardModeLanes, state.ParseBoardMode(" lanes "))
	assert.Equal(t, state.BoardModeEpics, state.ParseBoardMode(""))
	assert.Equal(t, state.BoardModeEpics, state.ParseBoardMode("nonsense"))
}

func TestEpicTitleFallsBackToTheKey(t *testing.T) {
	assert.Equal(t, "Checkout", state.EpicTitle(dto.EpicGroupDTO{Key: "A-1", Epic: &dto.IssueDTO{Summary: "Checkout"}}))
	assert.Equal(t, "A-1", state.EpicTitle(dto.EpicGroupDTO{Key: "A-1"}))
	assert.True(t, state.IsNoEpic(dto.EpicGroupDTO{Key: "none"}))
}

func TestProgressPercentRoundsDownAndHandlesEmptyEpics(t *testing.T) {
	assert.Equal(t, 0, state.ProgressPercent(dto.EpicGroupDTO{}))
	group := dto.EpicGroupDTO{Children: make([]dto.IssueDTO, 3), Done: 1}
	assert.Equal(t, 33, state.ProgressPercent(group))
}

func TestStatusVariantFollowsTheStatusName(t *testing.T) {
	cases := map[string]string{
		"Done":        "done",
		"Hecho":       "done",
		"In Progress": "working",
		"En curso":    "working",
		"In Review":   "review",
		"Blocked":     "attention",
		"To Do":       "backlog",
	}
	for status, want := range cases {
		assert.Equal(t, want, state.StatusVariant(status), status)
	}
}

func TestEpicRowsHangSubtasksFromTheirParentTask(t *testing.T) {
	parent := "FA-1"
	missing := "OTHER-9"
	children := []dto.IssueDTO{
		{Key: "FA-1"},
		{Key: "FA-2", ParentKey: &parent},
		{Key: "FA-4"},
		{Key: "FA-3", ParentKey: &parent},
		{Key: "FA-5", ParentKey: &missing},
	}

	rows := state.EpicRows(children)

	assert.Equal(t, []string{"FA-1", "FA-4", "FA-5"}, []string{rows[0].Issue.Key, rows[1].Issue.Key, rows[2].Issue.Key})
	assert.Len(t, rows, 3, "a subtask whose parent is not in the epic stays a row of its own")
	assert.Equal(t, []string{"FA-2", "FA-3"}, []string{rows[0].Subtasks[0].Key, rows[0].Subtasks[1].Key})
	assert.Empty(t, rows[1].Subtasks)
}

func TestEpicRowsKeepsASubtaskWhoseParentIsAlsoASubtaskAsItsOwnRow(t *testing.T) {
	top := "FA-1"
	middle := "FA-2"
	children := []dto.IssueDTO{
		{Key: "FA-1"},
		{Key: "FA-2", ParentKey: &top},
		{Key: "FA-3", ParentKey: &middle},
	}

	rows := state.EpicRows(children)

	require.Len(t, rows, 2, "no row is dropped")
	assert.Equal(t, "FA-1", rows[0].Issue.Key)
	require.Len(t, rows[0].Subtasks, 1)
	assert.Equal(t, "FA-2", rows[0].Subtasks[0].Key)
	assert.Equal(t, "FA-3", rows[1].Issue.Key)
	assert.Empty(t, rows[1].Subtasks, "a grandchild is never nested under its own parent")
}
