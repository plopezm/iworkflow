package state

import (
	"net/url"
	"sort"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// SubagentsView is the panel of the subagents of a task. Selected is the subagent whose detail is open, and Detail is
// that subagent. The selection survives only while the subagent is in the list; otherwise the first subagent, the one
// that most needs attention, is open. Scope is the page instance the panel
// answers to.
type SubagentsView struct {
	Scope     string
	TaskID    string
	Subagents []dto.SubagentDTO
	Selected  string
	Detail    *dto.SubagentDTO
	// Totals sums the team: the cards header shows it.
	Totals SubagentTotals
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

// SparkBar is one bar of the sparkline of a subagent: one tool call. Height is a percentage between 15 and 100 that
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
		height := 15 + size/40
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

// NewSubagentsView builds the team view of a task. A selection that is no longer in the list gives way to the first one.
func NewSubagentsView(scope string, taskID string, subagents []dto.SubagentDTO, selected string) SubagentsView {
	subagents = workingFirst(subagents)
	view := SubagentsView{Scope: scope, TaskID: taskID, Subagents: subagents}
	chosen := -1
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
		if subagents[index].ID == selected {
			chosen = index
		}
	}
	if chosen < 0 && len(subagents) > 0 {
		chosen = 0
	}
	if chosen >= 0 {
		view.Selected = subagents[chosen].ID
		view.Detail = &subagents[chosen]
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

// SubagentsPath is the address of the subagents panel of a task, with the page scope and the selected subagent when
// they are set.
func SubagentsPath(taskID string, scope string, selected string) string {
	return subagentsPath(taskID, scope, selected, false)
}

// SubagentsBodyPath is the address of the content of the subagents dialog alone: the list or the selected detail. It is
// what the dialog asks for when it refreshes or navigates, so that it never reopens a dialog the user closed.
func SubagentsBodyPath(taskID string, scope string, selected string) string {
	return subagentsPath(taskID, scope, selected, true)
}

func subagentsPath(taskID string, scope string, selected string, body bool) string {
	query := url.Values{}
	if body {
		query.Set("body", "1")
	}
	if scope != "" {
		query.Set("scope", scope)
	}
	if selected != "" {
		query.Set("selected", selected)
	}
	path := TaskPath(taskID) + "/subagents"
	if encoded := query.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}
