package components

import (
	"context"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// toggleClass is base, plus extra while on is true.
func toggleClass(base string, on bool, extra string) string {
	if on {
		return base + " " + extra
	}
	return base
}

// priorityOptions are the priorities of the create dialog, in the order the state declares them.
func priorityOptions(ctx context.Context) []shared.FormOption {
	options := make([]shared.FormOption, 0, len(state.PriorityOptions))
	for _, priority := range state.PriorityOptions {
		options = append(options, shared.FormOption{Value: priority, Label: priorityLabel(priority).T(ctx)})
	}
	return options
}

// viewModeOptions are the agent modes a task can be given. The empty choice, "follow the default", is the
// placeholder of the select.
func viewModeOptions(ctx context.Context) []shared.FormOption {
	return []shared.FormOption{
		{Value: "chat", Label: msgAgentModeChat.T(ctx)},
		{Value: "terminal", Label: msgAgentModeTerminal.T(ctx)},
	}
}

// BoardTitle is the title of a board tab: the board name, followed by the workspace name when one is shown.
func BoardTitle(ctx context.Context, workspaceName string) string {
	if workspaceName == "" {
		return msgBoard.T(ctx)
	}
	return msgBoard.T(ctx) + " · " + workspaceName
}

// workspaceBadgeClass is the class list of the workspace badge of a dashboard task. The color lives only in the
// dot inside it, never in the badge.
func workspaceBadgeClass() string {
	return "badge badge-muted hover:text-fg hover:border-fg/30 text-[11px] font-medium truncate max-w-[140px]"
}

// workspaceRailClass marks a dashboard card of a colored workspace with the rail of its color; an uncolored one
// gets nothing.
func workspaceRailClass(color string) string {
	if colorClass := shared.WorkspaceColorClass(color); colorClass != "" {
		return "ws-rail " + colorClass
	}
	return ""
}
