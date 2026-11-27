package state

// DefaultAgentModeView is what the default agent mode card shows. Mode is the wire value
// ("chat" or "terminal") the handler read from storage.
type DefaultAgentModeView struct {
	Mode  string
	Error string
}

// NewDefaultAgentModeView builds the view for a stored mode.
func NewDefaultAgentModeView(mode string) DefaultAgentModeView {
	return DefaultAgentModeView{Mode: mode}
}

// WithError returns the view with the message of a failed action.
func (v DefaultAgentModeView) WithError(message string) DefaultAgentModeView {
	v.Error = message
	return v
}

// IsTerminal reports whether the terminal mode is the chosen one.
func (v DefaultAgentModeView) IsTerminal() bool {
	return v.Mode == "terminal"
}
