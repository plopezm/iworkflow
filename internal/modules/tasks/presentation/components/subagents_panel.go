package components

import (
	"context"
	"strconv"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// subagentStatusLabel is the readable state of a subagent. The statuses are the ones the runtimes report.
func subagentStatusLabel(ctx context.Context, status string) string {
	switch status {
	case "queued":
		return msgStatusQueued.T(ctx)
	case "running":
		return msgStatusRunning.T(ctx)
	case "waiting":
		return msgStatusWaiting.T(ctx)
	case "completed":
		return msgStatusCompleted.T(ctx)
	case "failed":
		return msgStatusFailed.T(ctx)
	case "cancelled":
		return msgStatusCancelled.T(ctx)
	case "timed_out":
		return msgStatusTimedOut.T(ctx)
	default:
		return msgStatusUnknown.T(ctx)
	}
}

// subagentStatusVariant is the colour of the badge of a subagent state.
func subagentStatusVariant(status string) string {
	switch status {
	case "running":
		return "info"
	case "waiting", "timed_out":
		return "warn"
	case "completed":
		return "ok"
	case "failed":
		return "error"
	default:
		return "muted"
	}
}

// subagentDisplayName is the agent of a subagent and, when it has one, its label.
func subagentDisplayName(subagent dto.SubagentDTO) string {
	if subagent.Label != nil && *subagent.Label != "" {
		return subagent.Agent + " · " + *subagent.Label
	}
	return subagent.Agent
}

// subagentActivity summarises the work of a subagent: its turns and its tool calls.
func subagentActivity(ctx context.Context, turns uint32, tools uint32) string {
	return msgActivitySummary.Fmt(ctx, map[string]string{
		"turns": strconv.FormatUint(uint64(turns), 10),
		"tools": strconv.FormatUint(uint64(tools), 10),
	})
}

// subagentCount is the number of subagents still working, as the badge of the entry shows it.
func subagentCount(active uint32) string {
	return strconv.FormatUint(uint64(active), 10)
}

// isWorking reports whether a subagent status is one of a subagent that has not finished.
func isWorking(status string) bool {
	return status == "running" || status == "queued" || status == "waiting"
}

// SubagentTabTitle is the title of the dock tab of a subagent: its agent and label.
func SubagentTabTitle(subagent dto.SubagentDTO) string {
	return subagentDisplayName(subagent)
}

// SubagentFallbackTitle is the title of the tab of a subagent that cannot be read.
func SubagentFallbackTitle(ctx context.Context) string {
	return msgSubagentTitle.T(ctx)
}

// SubagentsTabTitle is the title of the dock tab of the team of a task.
func SubagentsTabTitle(ctx context.Context) string {
	return msgSubagents.T(ctx)
}
