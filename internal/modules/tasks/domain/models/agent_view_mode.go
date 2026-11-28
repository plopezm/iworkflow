package models

import (
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// AgentViewMode is how the agents screen shows a task: as a chat or as the agent's own terminal UI.
// Its string value is the one stored in the database.
type AgentViewMode string

// View modes.
const (
	AgentViewModeChat     AgentViewMode = "chat"
	AgentViewModeTerminal AgentViewMode = "terminal"
)

// String returns the stored form of the mode.
func (m AgentViewMode) String() string {
	return string(m)
}

// ParseAgentViewMode converts a name to a mode. Blank input is the default (chat); the boolean is false
// for names that are not a known mode.
func ParseAgentViewMode(raw string) (AgentViewMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(AgentViewModeChat):
		return AgentViewModeChat, true
	case string(AgentViewModeTerminal):
		return AgentViewModeTerminal, true
	default:
		return "", false
	}
}

// validateViewMode keeps an unset mode unset (the caller then takes the user's default) and rejects unknown names.
func validateViewMode(raw AgentViewMode) (AgentViewMode, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return "", nil
	}
	mode, ok := ParseAgentViewMode(string(raw))
	if !ok {
		return "", werrors.InvalidViewMode(string(raw)) //nolint:wrapcheck // domain error: its text is user-visible and returned unwrapped
	}
	return mode, nil
}
