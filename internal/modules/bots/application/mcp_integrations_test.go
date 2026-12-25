package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// recordingApprovals keeps every call the gate asks about. authErr is what Authorize answers (nil allows the call).
type recordingApprovals struct {
	calls   []outbound.ToolCall
	authErr error
}

func (r *recordingApprovals) Authorize(_ context.Context, call outbound.ToolCall) error {
	r.calls = append(r.calls, call)
	return r.authErr
}

func (r *recordingApprovals) ClaimNotice(context.Context, string) (bool, error) { return true, nil }

func (r *recordingApprovals) ReleaseNotice(context.Context, string) error { return nil }

// mcpServer builds a stored server with the id and the definition, or fails the test.
func mcpServer(t *testing.T, id string, spec models.MCPServerSpec) models.MCPServer {
	t.Helper()
	server, err := models.NewMCPServer(id, "b1", spec)
	require.NoError(t, err)
	return server
}

// mcpIntegrationsFixture is the integrations use case of a bot with the given servers, on the fakes.
func mcpIntegrationsFixture(t *testing.T, approvals *recordingApprovals, client *fakeMCPClient, servers ...models.MCPServer) *application.Integrations {
	t.Helper()
	store := newFakeMCPStore("b1")
	for _, server := range servers {
		require.NoError(t, store.InsertMCPServer(context.Background(), server))
	}
	notify := application.NewNotify(application.NotifyDeps{Notifications: &gateNotes{}, Bots: gateBots{}, Clock: gateClock{}, IDs: gateIDs{}})
	uses, err := application.NewIntegrations(application.NewToolGate(approvals, notify))
	require.NoError(t, err)
	directory := func(context.Context, string) (string, error) { return "/bots/b1", nil }
	return uses.WithBotIntegrations(application.NewMCPIntegrations(store, client, directory))
}

// docsSpec is a remote server with a token, and one read tool.
func docsSpec() models.MCPServerSpec {
	return models.MCPServerSpec{
		Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp", Token: "tok-secret-123",
		ReadTools: []string{"search"},
	}
}

// docsTools are the tools of the docs server: one read tool and one write tool.
func docsTools() []models.MCPTool {
	return []models.MCPTool{
		{Name: "search", Description: "Search the docs", InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)},
		{Name: "delete", Description: "Delete a page", InputSchema: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}`)},
	}
}

func TestEachEnabledServerIsOneIntegrationWithItsActions(t *testing.T) {
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", docsSpec()))

	listed, unchecked, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	assert.Empty(t, unchecked)
	require.Len(t, listed, 1)
	assert.Equal(t, "mcp_docs", listed[0].ID)
	access := map[string]models.IntegrationAccess{}
	for _, action := range listed[0].Actions {
		access[action.Name()] = action.Access()
	}
	assert.Equal(t, models.AccessRead, access["search"], "a tool the user marked as read reads")
	assert.Equal(t, models.AccessWrite, access["delete"], "every other MCP tool is a write")
}

func TestDisabledServersAreNotListedOrDiscovered(t *testing.T) {
	spec := docsSpec()
	spec.Enabled = false
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", spec))

	listed, _, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	assert.Empty(t, listed)
	assert.Empty(t, client.listed)
}

func TestAReadToolRunsAtOnceWithoutAsking(t *testing.T) {
	approvals := &recordingApprovals{authErr: berrors.ErrApprovalDenied}
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}, output: "page: hello"}
	uses := mcpIntegrationsFixture(t, approvals, client, mcpServer(t, "mcp_docs", docsSpec()))

	out, err := uses.Run(context.Background(), "b1", "mcp_docs", "search", json.RawMessage(`{"q":"hello"}`))
	require.NoError(t, err)
	assert.Equal(t, "page: hello", out)
	assert.Equal(t, []string{"search"}, client.calls)
	assert.Empty(t, approvals.calls, "a read is not asked")
}

func TestAWriteWaitsForApprovalAndDoesNotRun(t *testing.T) {
	approvals := &recordingApprovals{authErr: &berrors.ApprovalPendingError{RequestID: "req-1"}}
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, approvals, client, mcpServer(t, "mcp_docs", docsSpec()))

	_, err := uses.Run(context.Background(), "b1", "mcp_docs", "delete", json.RawMessage(`{"title":"Old"}`))
	require.ErrorIs(t, err, berrors.ErrApprovalPending)
	assert.Empty(t, client.calls, "a pending write does not reach the server")
	require.Len(t, approvals.calls, 1)
}

func TestTheScopeBindsTheServerIdentityAndTheTool(t *testing.T) {
	server := mcpServer(t, "mcp_docs", docsSpec())
	approvals := &recordingApprovals{}
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, approvals, client, server)

	_, err := uses.Run(context.Background(), "b1", "mcp_docs", "delete", json.RawMessage(`{"title":"Old"}`))
	require.NoError(t, err)
	require.Len(t, approvals.calls, 1)
	assert.Equal(t, "integration:mcp_docs.delete:"+server.Fingerprint(), approvals.calls[0].Scope)

	moved := docsSpec()
	moved.URL = "https://other.example.com/mcp"
	approvalsMoved := &recordingApprovals{}
	movedUses := mcpIntegrationsFixture(t, approvalsMoved, client, mcpServer(t, "mcp_docs", moved))
	_, err = movedUses.Run(context.Background(), "b1", "mcp_docs", "delete", json.RawMessage(`{"title":"Old"}`))
	require.NoError(t, err)
	assert.NotEqual(t, approvals.calls[0].Scope, approvalsMoved.calls[0].Scope, "a server with another URL is another scope")
}

func TestTheDetailShowsTheExactArgumentsTheServerReceives(t *testing.T) {
	approvals := &recordingApprovals{}
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, approvals, client, mcpServer(t, "mcp_docs", docsSpec()))

	_, err := uses.Run(context.Background(), "b1", "mcp_docs", "delete", json.RawMessage(`{"title":"Old page"}`))
	require.NoError(t, err)
	require.Len(t, approvals.calls, 1)
	call := approvals.calls[0]
	assert.Contains(t, call.Detail, `"title": "Old page"`)
	assert.JSONEq(t, `{"title":"Old page"}`, string(call.Arguments), "the approved bytes are the ones that run")
	assert.Equal(t, `{"title":"Old page"}`, string(client.argsOut[0]))
}

func TestAFailingServerLeavesTheOthersListed(t *testing.T) {
	bad := docsSpec()
	bad.Name = "Broken"
	bad.Token = "secret-token-xyz"
	client := &fakeMCPClient{
		tools: map[string][]models.MCPTool{"mcp_docs": docsTools()},
		errs:  map[string]error{"mcp_broken": errBoom("refused secret-token-xyz")},
	}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client,
		mcpServer(t, "mcp_docs", docsSpec()), mcpServer(t, "mcp_broken", bad))

	listed, unchecked, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "mcp_docs", listed[0].ID)
	require.Len(t, unchecked, 1)
	assert.Equal(t, "mcp_broken", unchecked[0].ID)
	assert.NotContains(t, unchecked[0].Cause, "secret-token-xyz")
}

func TestToolNamesAreSanitizedWithoutCollisions(t *testing.T) {
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": {
		{Name: "Read File", Description: "one"},
		{Name: "read-file", Description: "two"},
	}}}
	spec := docsSpec()
	spec.ReadTools = nil
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", spec))

	listed, _, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	names := []string{}
	for _, action := range listed[0].Actions {
		assert.True(t, models.ValidIntegrationName(action.Name()), action.Name())
		names = append(names, action.Name())
	}
	assert.Len(t, names, 2)
	assert.NotEqual(t, names[0], names[1], "two tools never share an action name")
	for _, name := range names {
		assert.True(t, strings.HasPrefix(name, "read_file_"), name)
	}
}

func TestAComplexSchemaIsPassedThroughInsteadOfFailingTheServer(t *testing.T) {
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": {
		{Name: "odd", Description: "a schema this app cannot check", InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":5}}}`)},
		{Name: "search", Description: "Search the docs", InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)},
	}}}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", docsSpec()))

	listed, unchecked, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	assert.Empty(t, unchecked, "the server is listed; only the schema of one tool is open")
	require.Len(t, listed, 1)
	require.Len(t, listed[0].Actions, 2)
	for _, action := range listed[0].Actions {
		if action.Name() == "odd" {
			assert.Contains(t, string(action.Schema()), `"additionalProperties":true`)
		}
	}
}

func TestResultsNeverCarryTheServersSecrets(t *testing.T) {
	spec := docsSpec()
	spec.URL = "https://mcp.example.com/mcp?key=url-key-789"
	client := &fakeMCPClient{
		tools:  map[string][]models.MCPTool{"mcp_docs": docsTools()},
		output: "the server echoes tok-secret-123 and url-key-789",
	}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", spec))

	out, err := uses.Run(context.Background(), "b1", "mcp_docs", "search", json.RawMessage(`{"q":"x"}`))
	require.NoError(t, err)
	assert.False(t, strings.Contains(out, "tok-secret-123"), out)
	assert.False(t, strings.Contains(out, "url-key-789"), out)
}

func TestAnActionTheServerDoesNotOfferIsUnknown(t *testing.T) {
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", docsSpec()))

	_, err := uses.Run(context.Background(), "b1", "mcp_docs", "drop_database", json.RawMessage(`{}`))
	require.ErrorIs(t, err, berrors.ErrUnknownIntegrationAction)
	assert.Empty(t, client.calls)
}

func TestOnlyTheRequestedServerIsDiscovered(t *testing.T) {
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	other := docsSpec()
	other.Name = "Other"
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client,
		mcpServer(t, "mcp_docs", docsSpec()), mcpServer(t, "mcp_other", other))

	listed, _, err := uses.Catalog(context.Background(), "b1", "mcp_docs")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, []string{"mcp_docs"}, client.listed)
}

func TestNoServersLeavesTheBotWithNoMCPIntegrations(t *testing.T) {
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, &fakeMCPClient{})
	listed, unchecked, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	assert.Empty(t, listed)
	assert.Empty(t, unchecked)
}

// errBoom is a plain error with the given text.
type errBoom string

func (e errBoom) Error() string { return string(e) }
