package outbound

import (
	"context"
	"encoding/json"

	"iworkflow/internal/modules/bots/domain/models"
)

// MCPServers stores the MCP servers of each bot. A server belongs to one bot and its id is unique within it.
type MCPServers interface {
	// ListMCPServers returns the servers of the bot, in name order.
	ListMCPServers(ctx context.Context, botID string) ([]models.MCPServer, error)
	// GetMCPServer fails with ErrMCPServerNotFound.
	GetMCPServer(ctx context.Context, botID string, id string) (models.MCPServer, error)
	// InsertMCPServer stores a new server. It fails with ErrBotNotFound when the bot does not exist, and changes nothing then.
	InsertMCPServer(ctx context.Context, server models.MCPServer) error
	// UpdateMCPServer replaces the definition of a server. It fails with ErrMCPServerNotFound.
	UpdateMCPServer(ctx context.Context, server models.MCPServer) error
	// DeleteMCPServer removes the server. It fails with ErrMCPServerNotFound.
	DeleteMCPServer(ctx context.Context, botID string, id string) error
}

// MCPRun says where a local MCP server runs: Folder is its own working directory, an app-owned folder under the data folder that
// the bot cannot write; Refused lists the real directories its command must not come from (the bot's directory and the workspaces
// the bot can write). A remote server ignores it.
type MCPRun struct {
	Folder  string
	Refused []string
}

// MCPLocator returns the run of a local server of a bot: its own folder, created when missing, and the directories refused. It
// fails when the bot's directory cannot be verified, since the refusal then cannot be judged.
type MCPLocator func(ctx context.Context, botID string, serverID string) (MCPRun, error)

// MCPClient reaches an MCP server: it lists the tools the server offers and calls one. run is where a local server runs (see
// MCPRun); a remote server ignores it. Every call opens its own connection and closes it before it returns, so nothing outlives the
// call.
type MCPClient interface {
	// ListTools returns the tools of the server, bounded. The names, descriptions and schemas are untrusted text.
	ListTools(ctx context.Context, server models.MCPServer, run MCPRun) ([]models.MCPTool, error)
	// CallTool calls one tool with the arguments as the caller sent them, and returns its text, bounded.
	CallTool(ctx context.Context, server models.MCPServer, run MCPRun, tool string, args json.RawMessage) (string, error)
}
