package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Rust: resolve_selection. The selected subagent survives only while it is in the list.
func TestSubagentsViewKeepsTheSelectionOnlyWhileTheSubagentExists(t *testing.T) {
	t.Parallel()
	list := []dto.SubagentDTO{{ID: "a"}, {ID: "b"}}

	assert.Equal(t, "b", state.NewSubagentsView("", "t1", list, "b").Selected)
	assert.Equal(t, "a", state.NewSubagentsView("", "t1", list, "gone").Selected, "a vanished subagent falls back to the first one")
	assert.Equal(t, "a", state.NewSubagentsView("", "t1", list, "").Selected, "with no selection the first subagent is open")
	assert.Empty(t, state.NewSubagentsView("", "t1", nil, "").Selected, "no subagents, nothing to select")
	assert.Nil(t, state.NewSubagentsView("", "t1", nil, "").Detail)
}

// The team view opens on the subagent that needs attention: the working ones are listed first.
func TestSubagentsViewOpensOnTheFirstWorkingSubagent(t *testing.T) {
	t.Parallel()
	list := []dto.SubagentDTO{{ID: "done", Status: "completed"}, {ID: "live", Status: "running"}}

	assert.Equal(t, "live", state.NewSubagentsView("", "t1", list, "").Selected)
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

	totals := state.NewSubagentsView("", "t1", list, "").Totals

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

// The subagents tab is one of the tabs of a task.
func TestTheSubagentsTabIsParsedAndHasItsAddress(t *testing.T) {
	t.Parallel()

	tab, ok := state.ParseTaskTab("subagents")
	assert.True(t, ok)
	assert.Equal(t, state.TaskTabSubagents, tab)
	assert.Equal(t, "/tasks/t1/tabs/subagents?scope=abc123", state.TaskTabs{Scope: "abc123", TaskID: "t1"}.Path(state.TaskTabSubagents))
}

// The path carries the selection and the scope only when they are set, so the list address stays plain.
func TestSubagentsPathCarriesTheSelectionAndTheScope(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/tasks/t1/subagents", state.SubagentsPath("t1", "", ""))
	assert.Equal(t, "/tasks/t1/subagents?scope=abc123", state.SubagentsPath("t1", "abc123", ""))
	assert.Equal(t, "/tasks/t1/subagents?scope=abc123&selected=s1", state.SubagentsPath("t1", "abc123", "s1"))
}
