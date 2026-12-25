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

// MCPClient reaches an MCP server: it lists the tools the server offers and calls one. workdir is the verified directory of the
// bot, the working directory of a local server; a remote server ignores it. Every call opens its own connection and closes it
// before it returns, so nothing outlives the call.
type MCPClient interface {
	// ListTools returns the tools of the server, bounded. The names, descriptions and schemas are untrusted text.
	ListTools(ctx context.Context, server models.MCPServer, workdir string) ([]models.MCPTool, error)
	// CallTool calls one tool with the arguments as the caller sent them, and returns its text, bounded.
	CallTool(ctx context.Context, server models.MCPServer, workdir string, tool string, args json.RawMessage) (string, error)
}

// BotDirectory returns the verified real directory of a bot: the one its file tools use, refused when it was replaced, moved or
// holds the app's data folder. It is the working directory of a local MCP server.
type BotDirectory func(ctx context.Context, botID string) (string, error)
