package state

import (
	"net/url"
	"sort"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// SubagentsView is the panel of the subagents of a task: the totals of the team and one card per subagent, the ones
// still working first. A card opens the log of its subagent in a tab of its own (see SubagentTabPath). Scope is the page
// instance the panel answers to.
type SubagentsView struct {
	Scope     string
	TaskID    string
	Subagents []dto.SubagentDTO
	// Totals sums the team: the cards header shows it.
	Totals SubagentTotals
}

// SubagentLogView is the page of one subagent: its info on top and its log below. Found is false when the subagent is
// no longer in the list of the task. Scope is the page instance the page answers to.
type SubagentLogView struct {
	Scope    string
	TaskID   string
	Subagent dto.SubagentDTO
	Found    bool
}

// NewSubagentLogView picks the subagent with the given identifier out of the list of a task.
func NewSubagentLogView(scope string, taskID string, subagents []dto.SubagentDTO, subagentID string) SubagentLogView {
	view := SubagentLogView{Scope: scope, TaskID: taskID}
	for _, subagent := range subagents {
		if subagent.ID == subagentID {
			view.Subagent = subagent
			view.Found = true
			view.Subagent.ID = subagentID
			break
		}
	}
	if !view.Found {
		view.Subagent.ID = subagentID
	}
	return view
}

// SubagentTotals counts the subagents of a task by what the user cares about: still working (running or queued),
// waiting for an answer and finished (completed, failed, cancelled or timed out), plus every tool call they made.
type SubagentTotals struct {
	Working   uint32
	Waiting   uint32
	Finished  uint32
	ToolCalls uint32
}

// sparkMaxBars is how many tool calls the sparkline of a subagent shows: the most recent ones.
const sparkMaxBars = 12

// SparkBar is one bar of the sparkline of a subagent: one tool call. Height is a percentage between 25 and 100 that
// grows with the size of its output, and Error marks a failed call.
type SparkBar struct {
	Height uint8
	Error  bool
}

// SparkBars turns the thread of a subagent into the bars of its sparkline: one per tool call, the last twelve at most.
// The runtime reports no time per call yet, so the height stands for how much the call returned, not for its duration.
func SparkBars(thread []dto.SubagentItemDTO) []SparkBar {
	bars := make([]SparkBar, 0, sparkMaxBars)
	for _, item := range thread {
		if item.Kind != "tool" {
			continue
		}
		size := 0
		if item.Output != nil {
			size = len(*item.Output)
		}
		height := 25 + size/25
		if height > 100 {
			height = 100
		}
		bars = append(bars, SparkBar{Height: uint8(height), Error: item.IsError}) //nolint:gosec // clamped to 100 above
	}
	if len(bars) > sparkMaxBars {
		bars = bars[len(bars)-sparkMaxBars:]
	}
	return bars
}

// NewSubagentsView builds the team view of a task.
func NewSubagentsView(scope string, taskID string, subagents []dto.SubagentDTO) SubagentsView {
	subagents = workingFirst(subagents)
	view := SubagentsView{Scope: scope, TaskID: taskID, Subagents: subagents}
	for index := range subagents {
		switch subagents[index].Status {
		case "waiting":
			view.Totals.Waiting++
		case "running", "queued":
			view.Totals.Working++
		default:
			view.Totals.Finished++
		}
		view.Totals.ToolCalls = saturatingAdd(view.Totals.ToolCalls, subagents[index].ToolCalls)
	}
	return view
}

// workingFirst lists the subagents still working before the finished ones, keeping the given order inside each group,
// so what needs attention is on top. The list it receives is left untouched.
func workingFirst(subagents []dto.SubagentDTO) []dto.SubagentDTO {
	ordered := append([]dto.SubagentDTO(nil), subagents...)
	sort.SliceStable(ordered, func(i int, j int) bool {
		return isWorking(ordered[i].Status) && !isWorking(ordered[j].Status)
	})
	return ordered
}

// isWorking reports whether a subagent status is one of a subagent that has not finished.
func isWorking(status string) bool {
	return status == "running" || status == "queued" || status == "waiting"
}

// SubagentsTabPattern is the dock pattern of the tab of the team of a task.
const SubagentsTabPattern = "/tasks/{id}/subagents"

// SubagentsTabPath is the address of the dock tab that lists the subagents of a task.
func SubagentsTabPath(taskID string) string {
	return TaskPath(taskID) + "/subagents"
}

// SubagentsBodyPath is the address of the content of the team tab alone. It is what the tab asks for when it refreshes.
func SubagentsBodyPath(taskID string, scope string) string {
	path := TaskPath(taskID) + "/subagents-body"
	if scope != "" {
		path += "?" + url.Values{"scope": {scope}}.Encode()
	}
	return path
}

// SubagentTabPattern is the dock pattern of the tab of one subagent.
const SubagentTabPattern = "/tasks/{id}/subagents/{subagent}"

// SubagentTabPath is the address of the dock tab that shows the info and the log of one subagent.
func SubagentTabPath(taskID string, subagentID string) string {
	return TaskPath(taskID) + "/subagents/" + url.PathEscape(subagentID)
}

// SubagentLogBodyPath is the address of the content of the tab of a subagent alone: what the tab asks for when it
// refreshes.
func SubagentLogBodyPath(taskID string, subagentID string, scope string) string {
	path := TaskPath(taskID) + "/subagent-log/" + url.PathEscape(subagentID)
	if scope != "" {
		path += "?" + url.Values{"scope": {scope}}.Encode()
	}
	return path
}
