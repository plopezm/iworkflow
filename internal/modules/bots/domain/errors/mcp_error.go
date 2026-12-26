package errors

import "errors"

// Errors of the MCP servers a bot may use. Callers test them with errors.Is.
var (
	// ErrInvalidMCPServer means a server definition breaks an invariant (a URL that is not https, a command that is missing, an
	// environment name that is not safe). The message names the field, never a value.
	ErrInvalidMCPServer = errors.New("invalid MCP server")
	// ErrMCPServerNotFound means the bot has no MCP server with that id.
	ErrMCPServerNotFound = errors.New("MCP server not found")
	// ErrMCPLocalNotConfirmed means a local command was not confirmed. A local command runs on this machine, so it is saved
	// only once the user has confirmed it.
	ErrMCPLocalNotConfirmed = errors.New("a local command runs on this machine: confirm it to save the server")
)
