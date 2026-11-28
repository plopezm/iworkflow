package state

import "iworkflow/internal/modules/preferences/domain/models"

// DefaultAgentModeView is what the default agent mode card shows. Mode is the stored mode the handler read.
type DefaultAgentModeView struct {
	Mode  models.DefaultAgentMode
	Error string
}

// NewDefaultAgentModeView builds the view for a stored mode.
func NewDefaultAgentModeView(mode models.DefaultAgentMode) DefaultAgentModeView {
	return DefaultAgentModeView{Mode: mode}
}

// WithError returns the view with the message of a failed action.
func (v DefaultAgentModeView) WithError(message string) DefaultAgentModeView {
	v.Error = message
	return v
}

// Options returns every mode the card offers, in order.
func (v DefaultAgentModeView) Options() []models.DefaultAgentMode {
	return models.DefaultAgentModes()
}

// IsSelected reports whether mode is the stored one.
func (v DefaultAgentModeView) IsSelected(mode models.DefaultAgentMode) bool {
	return v.Mode == mode
}
