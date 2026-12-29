package di

import "iworkflow/internal/core/clilogin"

// WithCLILogins gives the module the sign-in runner of the composition root. The root owns it: its Close ends the logins of
// every CLI when the app shuts down. Without the option the module makes its own.
func WithCLILogins(runner *clilogin.Runner) ModuleOption {
	return func(s *moduleSettings) { s.logins = runner }
}
