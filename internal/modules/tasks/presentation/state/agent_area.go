package state

// ViewModeTerminal is the stored view mode that shows the agent's own terminal UI instead of the chat.
const ViewModeTerminal = "terminal"

// AgentArea says which body the area under the header of a task shows.
type AgentArea uint8

const (
	// AgentAreaChat is the transcript and the message box.
	AgentAreaChat AgentArea = iota
	// AgentAreaTerminal is the agent's terminal UI, in its xterm.
	AgentAreaTerminal
	// AgentAreaStarting is a placeholder for a terminal task whose session does not exist yet. It refreshes itself.
	AgentAreaStarting
)

// AgentAreaOf decides the body of the agent area. A terminal task shows its terminal once the session exists. While it
// starts, it shows the placeholder. Otherwise, including when the runtime of the task runs in chat, the chat is shown.
func AgentAreaOf(view TaskDetailView) AgentArea {
	if view.ViewMode != ViewModeTerminal {
		return AgentAreaChat
	}
	if view.TerminalSessionID != "" {
		return AgentAreaTerminal
	}
	if view.TerminalStarting {
		return AgentAreaStarting
	}
	return AgentAreaChat
}

// agentAreaRefreshEvery is how often the placeholder asks for the area again.
const agentAreaRefreshEvery = "1s"

// AgentAreaPath is the address that answers the agent area of a task in the scope. Only the placeholder asks for it.
func AgentAreaPath(taskID string, scope string) string {
	return "/tasks/" + taskID + "/agent-area?scope=" + scope
}

// ValidAgentAreaScope reports whether a scope taken from the query is one the page generates: lowercase letters and
// digits, at most 16 of them. Anything else makes the page pick a fresh scope.
func ValidAgentAreaScope(scope string) bool {
	if scope == "" || len(scope) > 16 {
		return false
	}
	for _, c := range scope {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// AgentAreaRefresh is the attribute set of the placeholder: it asks for the area every second and morphs the whole
// wrapper, which is replaced by the terminal or the chat as soon as the agent has its session. Its element carries
// the id of the area, so the outer morph keeps the same position in the page. The other states carry no refresh.
func AgentAreaRefresh(view TaskDetailView) map[string]string {
	if AgentAreaOf(view) != AgentAreaStarting {
		return nil
	}
	return map[string]string{
		"hx-get":     AgentAreaPath(view.Task.ID, view.Scope),
		"hx-trigger": "every " + agentAreaRefreshEvery,
		"hx-swap":    "morph:outerHTML",
		"hx-sync":    "this:replace",
	}
}
