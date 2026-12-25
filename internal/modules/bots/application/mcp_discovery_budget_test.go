package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// blockingMCPClient answers no listing until its context ends, and counts the listings it was asked for.
type blockingMCPClient struct{ calls int }

func (c *blockingMCPClient) ListTools(ctx context.Context, _ models.MCPServer, _ outbound.MCPRun) ([]models.MCPTool, error) {
	c.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}

func (c *blockingMCPClient) CallTool(context.Context, models.MCPServer, outbound.MCPRun, string, json.RawMessage) (string, error) {
	return "", errors.New("not called")
}

// Discovery of a bot's servers shares one time budget: once the time is spent, the servers left are not asked for their tools,
// so dead servers do not add up to a wait per server.
func TestDiscoveryStopsAskingOnceItsTimeIsSpent(t *testing.T) {
	store := newFakeMCPStore("b1")
	for _, id := range []string{"mcp_one", "mcp_two"} {
		require.NoError(t, store.InsertMCPServer(context.Background(), mcpServer(t, id, docsSpec())))
	}
	client := &blockingMCPClient{}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	integrations, err := application.NewMCPIntegrations(store, client, fakeLocate).IntegrationsOf(ctx, "b1", "")

	require.NoError(t, err)
	require.Len(t, integrations, 2, "every enabled server is still listed")
	assert.Equal(t, 1, client.calls, "the second server is not asked for its tools once the time is spent")
	for _, integration := range integrations {
		ok, err := integration.Configured(context.Background())
		assert.False(t, ok)
		assert.Error(t, err)
	}
}
