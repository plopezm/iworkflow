package state

import "net/url"

// BotMCPPattern is the dock route of the MCP servers tab of one bot.
const BotMCPPattern = "/bots/bot/{id}/mcp"

// Notices of the MCP servers screen.
const (
	// NoticeMCPSaved confirms a saved server.
	NoticeMCPSaved Notice = "mcp_saved"
	// NoticeMCPRemoved confirms a removed server.
	NoticeMCPRemoved Notice = "mcp_removed"
	// NoticeMCPMarksSaved confirms the read marks of a server.
	NoticeMCPMarksSaved Notice = "mcp_marks_saved"
)

// BotMCPURL is the MCP servers tab of one bot.
func BotMCPURL(id string) string { return botURL(id, "/mcp") }

// BotMCPScreenURL is the MCP servers screen of one bot without its editor.
func BotMCPScreenURL(id string) string { return botURL(id, "/mcp/screen") }

// BotMCPEditorURL is the editor of one server of a bot, or of a new one when serverID is empty.
func BotMCPEditorURL(id string, serverID string) string {
	editor := botURL(id, "/mcp/editor")
	if serverID == "" {
		return editor
	}
	return editor + "?id=" + url.QueryEscape(serverID)
}

// BotMCPSaveURL saves a server: a new one, or the stored one the form names.
func BotMCPSaveURL(id string) string { return botURL(id, "/mcp/save") }

// BotMCPDeleteURL removes one server of a bot.
func BotMCPDeleteURL(id string, serverID string) string {
	return botURL(id, "/mcp/"+url.PathEscape(serverID)+"/delete")
}

// BotMCPTestURL tests the connection to one server of a bot and lists its tools.
func BotMCPTestURL(id string, serverID string) string {
	return botURL(id, "/mcp/"+url.PathEscape(serverID)+"/test")
}

// BotMCPReadsURL saves which tools of one server are marked as read, then tests it again.
func BotMCPReadsURL(id string, serverID string) string {
	return botURL(id, "/mcp/"+url.PathEscape(serverID)+"/reads")
}

// BotMCPHostID is the element that holds the MCP servers screen of one bot.
func BotMCPHostID(id string) string { return screenHostID("bot-mcp", id) }

// MCPScreen is the MCP servers tab of one bot: its servers, or the editor of one, with the tools of the last test.
type MCPScreen struct {
	BotID   string
	BotName string
	// IntegrationsOff says the bot lacks the integrations toolset, so none of its servers is offered to it.
	IntegrationsOff bool
	Rows            []MCPRow
	// Editor is the form of a server; nil shows the list.
	Editor *MCPForm
	// Test is the result of the last test of a server, shown under its row; nil shows none.
	Test    *MCPTestPanel
	Notice  Notice
	Failure string
}

// MCPRow is one server of the list. It carries no secret: the token is reduced to HasToken and the environment to its names.
type MCPRow struct {
	ID          string
	Name        string
	Kind        string
	Enabled     bool
	URL         string
	AuthHeader  string
	HasToken    bool
	CommandLine string
	EnvNames    []string
	ReadTools   []string
}

// MCPForm is the editor of a server. Token is never part of it: the field is empty and HasToken says whether one is stored. Env
// is one NAME=VALUE per line, and a stored value is never filled in: a name without a value keeps the stored one.
type MCPForm struct {
	ID           string
	Name         string
	Kind         string
	Enabled      bool
	URL          string
	AuthHeader   string
	HasToken     bool
	ClearToken   bool
	Command      string
	Args         string
	Env          string
	ConfirmLocal bool
	// StoredCommand is the command a stored local server runs, shown in full before the user confirms a change of it.
	StoredCommand string
	// ReadTools are kept on save, so the marks survive an edit of the definition.
	ReadTools []string
}

// MCPTestPanel is the result of a test: the tools the server offers, or the cause it could not be reached.
type MCPTestPanel struct {
	ServerID string
	Tools    []MCPToolRow
	Error    string
}

// MCPToolRow is one tool of a tested server: the name the server gives it, the action name the bot calls it by, and whether it
// reads or writes.
type MCPToolRow struct {
	Tool        string
	Action      string
	Access      string
	Description string
	Read        bool
}
