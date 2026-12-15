package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The team view lists the working subagents first, so what needs attention is on top.
func TestSubagentsViewListsTheWorkingSubagentsFirst(t *testing.T) {
	t.Parallel()
	list := []dto.SubagentDTO{{ID: "done", Status: "completed"}, {ID: "live", Status: "running"}}

	view := state.NewSubagentsView("", "t1", list)

	assert.Equal(t, "live", view.Subagents[0].ID)
	assert.Equal(t, "done", list[0].ID, "the given list is left untouched")
}

// The page of a subagent finds it by identifier and says so when it left the list.
func TestSubagentLogViewFindsTheSubagentOnlyWhileItExists(t *testing.T) {
	t.Parallel()
	list := []dto.SubagentDTO{{ID: "a", Agent: "claude"}, {ID: "b", Agent: "pi"}}

	found := state.NewSubagentLogView("sc", "t1", list, "b")
	assert.True(t, found.Found)
	assert.Equal(t, "pi", found.Subagent.Agent)

	gone := state.NewSubagentLogView("sc", "t1", list, "gone")
	assert.False(t, gone.Found)
	assert.Equal(t, "gone", gone.Subagent.ID, "the refresh keeps asking for the same subagent")
}

// The totals of the team: working (running or queued), waiting, finished (everything else) and every tool call.
func TestSubagentsViewCountsTheTeam(t *testing.T) {
	t.Parallel()
	list := []dto.SubagentDTO{
		{ID: "a", Status: "running", ToolCalls: 5},
		{ID: "b", Status: "queued", ToolCalls: 1},
		{ID: "c", Status: "waiting", ToolCalls: 2},
		{ID: "d", Status: "completed", ToolCalls: 10},
		{ID: "e", Status: "failed"},
	}

	totals := state.NewSubagentsView("", "t1", list).Totals

	assert.Equal(t, state.SubagentTotals{Working: 2, Waiting: 1, Finished: 2, ToolCalls: 18}, totals)
}

// The sparkline has one bar per tool call, the last twelve at most, taller for more output, and red for an error.
func TestSparkBarsAreOnePerToolCallAndMarkErrors(t *testing.T) {
	t.Parallel()
	long := string(make([]byte, 4000))
	short := "ok"
	thread := []dto.SubagentItemDTO{
		{Kind: "text", Text: "not a tool"},
		{Kind: "tool", Output: &short},
		{Kind: "tool", Output: &long, IsError: true},
		{Kind: "tool"},
	}

	bars := state.SparkBars(thread)

	assert.Len(t, bars, 3, "only tool calls count")
	assert.True(t, bars[1].Error)
	assert.False(t, bars[0].Error)
	assert.Greater(t, bars[1].Height, bars[0].Height, "more output is a taller bar")
	assert.LessOrEqual(t, bars[1].Height, uint8(100))
	assert.GreaterOrEqual(t, bars[2].Height, uint8(25), "a bar is never invisible")

	many := make([]dto.SubagentItemDTO, 30)
	for i := range many {
		many[i] = dto.SubagentItemDTO{Kind: "tool"}
	}
	assert.Len(t, state.SparkBars(many), 12, "the sparkline keeps the last twelve")
}

// The team is a tab of the central dock, not one of the tabs inside the task page.
func TestTheSubagentsAreNotATabInsideTheTaskPage(t *testing.T) {
	t.Parallel()

	_, ok := state.ParseTaskTab("subagents")
	assert.False(t, ok)
}

// The team tab has its own address, and its body refreshes through another one that carries the scope when it is set.
func TestSubagentsTabAndBodyAddresses(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/tasks/t1/subagents", state.SubagentsTabPath("t1"))
	assert.Equal(t, "/tasks/t1/subagents-body", state.SubagentsBodyPath("t1", ""))
	assert.Equal(t, "/tasks/t1/subagents-body?scope=abc123", state.SubagentsBodyPath("t1", "abc123"))
}

// Each subagent has a tab of its own, and the tab refreshes through its own body address.
func TestSubagentTabAndLogBodyAddresses(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/tasks/t1/subagents/s%2F1", state.SubagentTabPath("t1", "s/1"))
	assert.Equal(t, "/tasks/t1/subagent-log/s1", state.SubagentLogBodyPath("t1", "s1", ""))
	assert.Equal(t, "/tasks/t1/subagent-log/s1?scope=abc123", state.SubagentLogBodyPath("t1", "s1", "abc123"))
}
