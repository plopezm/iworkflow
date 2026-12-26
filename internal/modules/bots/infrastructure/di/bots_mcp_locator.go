package di

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// mcpServersFolder is the folder under the data folder that holds each local MCP server's own folder: <data>/mcp-servers/<bot>/<server>.
const mcpServersFolder string = "mcp-servers"

// newMCPLocator returns the locator of the local MCP servers. Each server runs in its own folder under the data folder, created with
// mode 0700 and never the bot's directory: the bot's file tools and its sandbox cannot write the data folder. The bot's verified
// directory and the workspaces the bot can write are refused as the source of a command, so a server cannot start code the bot wrote.
// data is the real path of the data folder.
func newMCPLocator(data string, roots guard.RootLookup, grants tools.WorkspaceGrants) outbound.MCPLocator {
	return func(ctx context.Context, botID string, serverID string) (outbound.MCPRun, error) {
		if err := models.ValidateID(botID); err != nil {
			return outbound.MCPRun{}, fmt.Errorf("the server's folder: %w", err)
		}
		if !strings.HasPrefix(serverID, "mcp_") || !models.ValidIntegrationName(serverID) {
			return outbound.MCPRun{}, fmt.Errorf("the server's folder: %q is not an MCP server id", serverID)
		}
		botDir, err := roots(ctx, botID)
		if err != nil {
			return outbound.MCPRun{}, fmt.Errorf("the bot's directory is not usable: %w", err)
		}
		granted, err := grants.Granted(ctx, botID)
		if err != nil {
			return outbound.MCPRun{}, fmt.Errorf("read the workspaces of %s: %w", botID, err)
		}
		refused := []string{botDir}
		for _, workspace := range granted {
			if workspace.Write {
				refused = append(refused, workspace.Path)
			}
		}
		folder := filepath.Join(data, mcpServersFolder, botID, serverID)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return outbound.MCPRun{}, fmt.Errorf("create the server's folder: %w", err)
		}
		if real, err := filepath.EvalSymlinks(folder); err != nil || real != folder {
			return outbound.MCPRun{}, fmt.Errorf("the server's folder %s is not a plain folder of the data folder", folder)
		}
		return outbound.MCPRun{Folder: folder, Refused: refused}, nil
	}
}
