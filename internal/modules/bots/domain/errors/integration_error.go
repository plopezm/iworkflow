package errors

import "errors"

// Errors of the integrations tool. The messages are read by the model. Callers test them with errors.Is.
var (
	// ErrInvalidIntegration means an integration or one of its actions breaks an invariant (a name that is not a safe
	// identifier, a duplicate, an unknown access, a schema that is not an object). Nothing is registered.
	ErrInvalidIntegration = errors.New("invalid integration")
	// ErrUnknownIntegration means no configured integration has the requested id.
	ErrUnknownIntegration = errors.New("unknown integration; list the integrations first")
	// ErrUnknownIntegrationAction means the integration has no action with the requested name.
	ErrUnknownIntegrationAction = errors.New("unknown action of the integration; list its actions first")
	// ErrInvalidIntegrationArguments means the arguments do not match the schema of the action. Nothing runs and nothing is asked.
	ErrInvalidIntegrationArguments = errors.New("invalid arguments for the action")
	// ErrIntegrationNotConfigured means the integration has no credentials or settings yet, so it cannot run.
	ErrIntegrationNotConfigured = errors.New("the integration is not configured")
	// ErrIntegrationUnavailable means the integration could not check its configuration or credentials, so the call did not
	// run. The message never carries a credential.
	ErrIntegrationUnavailable = errors.New("the integration cannot be checked; nothing was run")
	// ErrIntegrationFailed means the action ran and failed. Its message is scrubbed of credentials.
	ErrIntegrationFailed = errors.New("the integration action failed")
)
