package application_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// A server whose discovery failed reports why the call did not run, not that the action is unknown.
func TestRunAgainstAServerWhoseDiscoveryFailedReportsTheCause(t *testing.T) {
	token := docsSpec().Token
	client := &fakeMCPClient{errs: map[string]error{"mcp_docs": errBoom("connection refused, token " + token + " sent")}}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", docsSpec()))

	_, err := uses.Run(context.Background(), "b1", "mcp_docs", "search", json.RawMessage(`{"q":"x"}`))
	require.Error(t, err)
	assert.NotErrorIs(t, err, berrors.ErrUnknownIntegrationAction)
	assert.ErrorIs(t, err, berrors.ErrIntegrationUnavailable)
	assert.Contains(t, err.Error(), "connection refused")
	assert.NotContains(t, err.Error(), token)
}

// Listing an MCP server's content notes an external read on the call; a listing without one notes nothing.
func TestListingAnMCPServerNotesAnExternalRead(t *testing.T) {
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", docsSpec()))
	ctx, noted := application.WithExternalReads(context.Background())
	_, _, err := uses.Catalog(ctx, "b1", "")
	require.NoError(t, err)
	assert.True(t, noted(), "the MCP server's tools are external content")
}

func TestListingWithoutAnMCPServerNotesNothing(t *testing.T) {
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, &fakeMCPClient{})
	ctx, noted := application.WithExternalReads(context.Background())
	_, _, err := uses.Catalog(ctx, "b1", "")
	require.NoError(t, err)
	assert.False(t, noted())
}
