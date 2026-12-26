package application

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// remoteWithToken is a remote server whose token is token; an empty token means none.
func remoteWithToken(t *testing.T, token string) models.MCPServer {
	t.Helper()
	server, err := models.NewMCPServer("mcp_docs", "b1", models.MCPServerSpec{
		Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp", Token: token,
	})
	require.NoError(t, err)
	return server
}

// The cap keeps the first tools by shown name, so the tools offered do not depend on the order the server listed them in.
func TestToolCapKeepsTheFirstNamesAfterSorting(t *testing.T) {
	var tools []models.MCPTool
	for i := 129; i >= 0; i-- {
		tools = append(tools, models.MCPTool{Name: fmt.Sprintf("tool-%03d", i), InputSchema: json.RawMessage(`{"type":"object"}`)})
	}

	actions, err := mcpActionsOf(remoteWithToken(t, ""), tools)

	require.NoError(t, err)
	require.Len(t, actions, maxMCPToolsPerServer)
	shown := make([]string, 0, len(actions))
	for _, action := range actions {
		shown = append(shown, action.shown)
	}
	assert.Contains(t, shown, "tool-000")
	assert.NotContains(t, shown, "tool-128")
	assert.NotContains(t, shown, "tool-129")
}

// A secret that is a number is removed from a schema as well: a default of the same digits is a value the schema carries.
func TestNumericSecretIsRemovedFromASchema(t *testing.T) {
	tools := []models.MCPTool{{Name: "count", InputSchema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer","default":4242}}}`)}}

	actions, err := mcpActionsOf(remoteWithToken(t, "4242"), tools)

	require.NoError(t, err)
	require.Len(t, actions, 1)
	assert.NotContains(t, string(actions[0].action.Schema()), "4242")
	assert.NotContains(t, actions[0].action.Description(), mcpPassThroughNote, "the schema is kept, not replaced by the pass-through")
}

// A short secret does not corrupt the keywords of a schema: "properties" and "required" stay as the server wrote them, so the
// schema is kept and not replaced by the pass-through.
func TestShortSecretKeepsTheSchemaKeywords(t *testing.T) {
	tools := []models.MCPTool{{Name: "find", Description: "Find", InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`)}}

	actions, err := mcpActionsOf(remoteWithToken(t, "p"), tools)

	require.NoError(t, err)
	require.Len(t, actions, 1)
	schema := string(actions[0].action.Schema())
	assert.Contains(t, schema, `"properties"`)
	assert.Contains(t, schema, `"required"`)
	assert.NotContains(t, actions[0].action.Description(), mcpPassThroughNote)
}

// A short secret leaves the numbers of a schema as they are: only a number that is a whole secret, long enough to be one, goes.
func TestShortSecretKeepsTheSchemaNumbers(t *testing.T) {
	tools := []models.MCPTool{{Name: "find", InputSchema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer","minimum":1,"maximum":100,"enum":[1,10,100]}}}`)}}

	actions, err := mcpActionsOf(remoteWithToken(t, "1"), tools)

	require.NoError(t, err)
	require.Len(t, actions, 1)
	assert.JSONEq(t, `{"type":"object","properties":{"n":{"type":"integer","minimum":1,"maximum":100,"enum":[1,10,100]}}}`, string(actions[0].action.Schema()))
}
