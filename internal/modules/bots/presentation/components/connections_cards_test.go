package components

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The connections tab (S7) is the MCP servers card, with its new button in the head and the test panel under its server. The
// editor shows only the fields of the chosen kind. The fields of the other kind are still in the form: hidden, not removed, so
// what was typed is submitted and the local confirmation keeps working.

func mcpScreenWithEditor(kind string, confirm bool) state.MCPScreen {
	return state.MCPScreen{BotID: "bot-a", BotName: "Atlas", Rows: []state.MCPRow{
		{ID: "mcp-1", Name: "repos", Kind: "remote", Enabled: true, URL: "https://mcp.example.com/mcp", HasToken: true, AuthHeader: "Authorization"},
	}, Test: &state.MCPTestPanel{ServerID: "mcp-1", Tools: []state.MCPToolRow{{Tool: "buscar", Read: true, Access: "read", Action: "buscar", Description: "Busca"}}},
		Editor: &state.MCPForm{Name: "Docs", Kind: kind, URL: "https://x.example/mcp", Command: "fs-server", Args: "--root\ndocs", ConfirmLocal: confirm},
	}
}

func TestMCPServersAreACardWithTheNewButtonAndTheTestPanel(t *testing.T) {
	view := mcpScreenWithEditor("", false)
	view.Editor = nil
	html := renderES(t, MCPServers(view))
	card := cardOf(t, html, "data-mcp-rows")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, ">Servidores MCP<", "the card is titled Servidores MCP")
	assert.Contains(t, card, "Nuevo servidor", "the new button sits in the card")
	assert.Contains(t, card, `data-mcp="mcp-1"`, "the server is a row of the card")
	assert.Contains(t, card, `data-mcp-tools`, "the test panel sits under its server, in the card")
}

func TestMCPEditorIsACard(t *testing.T) {
	html := renderES(t, MCPServers(mcpScreenWithEditor("remote", false)))
	card := cardOf(t, html, "data-mcp-editor")

	assert.Contains(t, card, `class="sidebar-card-head`, "the editor card has its head")
}

func TestMCPEditorShowsOnlyTheFieldsOfTheChosenKind(t *testing.T) {
	remote := renderES(t, MCPServers(mcpScreenWithEditor("remote", false)))
	assert.NotContains(t, openingTag(t, remote, "data-mcp-remote"), " hidden", "the remote fields show when the kind is remote")
	assert.Contains(t, openingTag(t, remote, "data-mcp-local"), " hidden", "the local fields are hidden when the kind is remote")

	local := renderES(t, MCPServers(mcpScreenWithEditor("local", true)))
	assert.Contains(t, openingTag(t, local, "data-mcp-remote"), " hidden", "the remote fields are hidden when the kind is local")
	assert.NotContains(t, openingTag(t, local, "data-mcp-local"), " hidden", "the local fields show when the kind is local")
}

func TestMCPEditorKeepsTheValuesOfTheHiddenKind(t *testing.T) {
	remote := renderES(t, MCPServers(mcpScreenWithEditor("remote", false)))
	require.Contains(t, remote, `name="command"`, "the local command field stays in the form")
	assert.Contains(t, remote, `value="fs-server"`, "a typed command is submitted even while its fields are hidden")
	assert.Contains(t, remote, `name="url"`, "the remote URL field stays in the form")
}

func TestMCPEditorKeepsTheLocalConfirmationWorking(t *testing.T) {
	html := renderES(t, MCPServers(mcpScreenWithEditor("local", true)))
	box := openingTag(t, html, `name="confirm_local"`)

	assert.Contains(t, box, `name="confirm_local"`, "the confirmation is still a checkbox of the form")
	assert.Contains(t, box, "checked", "a confirmation given before a refused save stays given")
}
