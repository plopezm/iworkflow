package models

import (
	"testing"

	"github.com/stretchr/testify/assert"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// A relative command with a path separator is refused: the command is a bare program name or an absolute path.
func TestNewMCPServerRefusesARelativeCommandWithASeparator(t *testing.T) {
	for _, command := range []string{"./fs-server", "bin/fs-server", `bin\fs-server`, "../fs-server"} {
		_, err := NewMCPServer("mcp_files", "b1", MCPServerSpec{Name: "Files", Kind: MCPLocal, Enabled: true, Command: command})
		assert.ErrorIs(t, err, berrors.ErrInvalidMCPServer, command)
	}
	for _, command := range []string{"fs-server", "/usr/local/bin/fs-server"} {
		_, err := NewMCPServer("mcp_files", "b1", MCPServerSpec{Name: "Files", Kind: MCPLocal, Enabled: true, Command: command})
		assert.NoError(t, err, command)
	}
}

// The action name of a tool depends on its own name only: a server that adds a colliding tool does not move a grant.
func TestAssignActionNamesDoesNotMoveAToolWhenAnotherCollides(t *testing.T) {
	before := AssignActionNames([]string{"read-file", "search"})
	after := AssignActionNames([]string{"search", "Read File", "read-file"})
	assert.Equal(t, before[0], after[2], "read-file keeps its action name")
	assert.Equal(t, before[1], after[0], "search keeps its action name")
	assert.NotEqual(t, after[1], after[2], "the colliding tool gets another name")
	assert.Equal(t, "search", AssignActionNames([]string{"search"})[0], "a safe name is kept as it is")
}

// The URL the screen shows keeps its keys and drops its values; a URL with no query is shown as it is.
func TestRedactURLKeepsTheKeysAndDropsTheValues(t *testing.T) {
	assert.Equal(t, "https://mcp.example.com/mcp", RedactURL("https://mcp.example.com/mcp"))
	assert.Equal(t, "https://mcp.example.com/mcp?a=redacted&b=redacted", RedactURL("https://mcp.example.com/mcp?a=1&b=two"))
	assert.Equal(t, "https://mcp.example.com/mcp?", RedactURL("https://mcp.example.com/mcp?"), "an empty query adds no parameter")
}
