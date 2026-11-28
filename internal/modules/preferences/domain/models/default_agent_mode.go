package models

import (
	"strings"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
)

// DefaultAgentMode is how the agents screen shows a task by default: as a chat or as the agent's own terminal UI.
type DefaultAgentMode string

// The modes the user can choose. Chat is the default until a choice is stored.
const (
	DefaultAgentModeChat     DefaultAgentMode = "chat"
	DefaultAgentModeTerminal DefaultAgentMode = "terminal"
)

// DefaultAgentModes returns every mode the user can choose, in the order the settings card offers them.
func DefaultAgentModes() []DefaultAgentMode {
	return []DefaultAgentMode{DefaultAgentModeChat, DefaultAgentModeTerminal}
}

// ParseDefaultAgentMode validates a stored or posted value. Blank input is the default (chat);
// anything else that is not a known mode is an error.
func ParseDefaultAgentMode(raw string) (DefaultAgentMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(DefaultAgentModeChat):
		return DefaultAgentModeChat, nil
	case string(DefaultAgentModeTerminal):
		return DefaultAgentModeTerminal, nil
	default:
		return DefaultAgentModeChat, &domainerrors.InvalidAgentModeError{Value: raw}
	}
}

// String returns the wire value.
func (m DefaultAgentMode) String() string {
	return string(m)
}
