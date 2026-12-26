package components

import (
	"context"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mcpHost is the selector of the MCP servers screen of one bot: every action replaces it with the screen again.
func mcpHost(botID string) string { return hostSelector(state.BotMCPHostID(botID)) }

// mcpKindChoices are the kinds a server can be, for the select of the editor.
func mcpKindChoices(ctx context.Context) []ui.FormOption {
	return []ui.FormOption{
		{Value: "remote", Label: msgMCPKindRemote.T(ctx)},
		{Value: "local", Label: msgMCPKindLocal.T(ctx)},
	}
}

// BotMCPTabTitle is the title of the MCP servers tab of one bot.
func BotMCPTabTitle(ctx context.Context, botName string) string {
	return msgMCPTitle.T(ctx) + " · " + botName
}
