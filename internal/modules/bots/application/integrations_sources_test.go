package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// stubSource lists fixed integrations, as the source of a bot's own integrations does. only narrows it to one id.
type stubSource struct {
	list []outbound.Integration
	err  error
}

func (s stubSource) IntegrationsOf(_ context.Context, _ string, only string) ([]outbound.Integration, error) {
	if s.err != nil {
		return nil, s.err
	}
	var out []outbound.Integration
	for _, integration := range s.list {
		if only == "" || integration.ID() == only {
			out = append(out, integration)
		}
	}
	return out, nil
}

// stubIntegration is a configured integration with one read action.
type stubIntegration struct{ id string }

func (s stubIntegration) ID() string                                       { return s.id }
func (s stubIntegration) Name() string                                     { return "Stub " + s.id }
func (s stubIntegration) Configured(context.Context) (bool, error)         { return true, nil }
func (s stubIntegration) Secrets(context.Context) ([]string, error)        { return nil, nil }
func (s stubIntegration) Resource(string, json.RawMessage) (string, error) { return "resource", nil }
func (s stubIntegration) Summary(string, json.RawMessage) (string, error)  { return "summary", nil }
func (s stubIntegration) Execute(context.Context, string, json.RawMessage) (string, error) {
	return "ok", nil
}

func (s stubIntegration) Actions() []models.IntegrationAction {
	action, err := models.NewIntegrationAction("list_items", "Lists items.", models.AccessRead, json.RawMessage(`{"type":"object"}`))
	if err != nil {
		panic(err)
	}
	return []models.IntegrationAction{action}
}

// Bot integrations come from more than one source (the MCP servers and the cloud accounts). Adding a source must not
// hide the MCP servers the bot already had.
func TestBotSourcesKeepTheMCPServersListedBesideAnotherSource(t *testing.T) {
	store := newFakeMCPStore("b1")
	require.NoError(t, store.InsertMCPServer(context.Background(), mcpServer(t, "mcp_docs", docsSpec())))
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": docsTools()}}
	composite := application.NewBotSources(
		application.NewMCPIntegrations(store, client, fakeLocate),
		stubSource{list: []outbound.Integration{stubIntegration{id: "mail_work"}}},
	)
	uses := integrationsOver(t, &recordingApprovals{}, composite)

	listed, unchecked, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	assert.Empty(t, unchecked)
	ids := make([]string, 0, len(listed))
	for _, entry := range listed {
		ids = append(ids, entry.ID)
	}
	assert.Equal(t, []string{"mcp_docs", "mail_work"}, ids)
}

func TestBotSourcesRouteAnIdOnlyToTheSourceThatHasIt(t *testing.T) {
	composite := application.NewBotSources(stubSource{list: []outbound.Integration{stubIntegration{id: "mail_work"}}})
	uses := integrationsOver(t, &recordingApprovals{}, composite)

	listed, _, err := uses.Catalog(context.Background(), "b1", "mail_work")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "mail_work", listed[0].ID)

	_, _, err = uses.Catalog(context.Background(), "b1", "mail_missing")
	require.Error(t, err)
}

func TestBotSourcesReportAFailingSourceAndSkipNilOnes(t *testing.T) {
	failing := stubSource{err: errors.New("store is down")}
	composite := application.NewBotSources(nil, failing)
	uses := integrationsOver(t, &recordingApprovals{}, composite)

	_, _, err := uses.Catalog(context.Background(), "b1", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "store is down")

	healthy := application.NewBotSources(nil, stubSource{list: []outbound.Integration{stubIntegration{id: "mail_work"}}})
	listed, _, err := integrationsOver(t, &recordingApprovals{}, healthy).Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	require.Len(t, listed, 1)
}

// integrationsOver is the integrations use case of a bot whose own integrations come from source.
func integrationsOver(t *testing.T, approvals *recordingApprovals, source outbound.BotIntegrations) *application.Integrations {
	t.Helper()
	notify := application.NewNotify(application.NotifyDeps{Notifications: &gateNotes{}, Bots: gateBots{}, Clock: gateClock{}, IDs: gateIDs{}})
	uses, err := application.NewIntegrations(application.NewToolGate(approvals, notify))
	require.NoError(t, err)
	return uses.WithBotIntegrations(source)
}
