package models

import "encoding/json"

// MCPTool is one tool an MCP server offers, as the server reported it. Its name, description and schema are untrusted text: the
// application sanitizes them before the model sees them, and a schema it cannot check is passed through, not refused.
type MCPTool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}
