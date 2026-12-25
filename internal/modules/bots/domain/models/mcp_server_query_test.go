package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A query value is a secret as it is written as well as decoded: a server may echo the URL with the value still percent-encoded.
func TestQueryValuesAreSecretAsWrittenAndDecoded(t *testing.T) {
	server, err := NewMCPServer("mcp_query", "b1", MCPServerSpec{
		Name: "Query", Kind: MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp?key=a%2Fb%20c&plain=xyz",
	})
	require.NoError(t, err)

	values := server.Secrets()

	assert.Contains(t, values, "a/b c", "the decoded value")
	assert.Contains(t, values, "a%2Fb%20c", "the value as written")
	assert.Contains(t, values, "xyz")
}
