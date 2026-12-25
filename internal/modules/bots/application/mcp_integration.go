package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Limits of the tools of a server, as the model sees them.
const (
	// maxMCPToolsPerServer caps the tools one server contributes; the rest are left out.
	maxMCPToolsPerServer int = 128
	// maxMCPDescriptionRunes caps a tool's description. The part that remains room for a note stays under the action limit.
	maxMCPDescriptionRunes int = 240
	// mcpPassThroughSchema accepts any arguments: the server checks them. It is used when the schema of a tool is not one this app
	// can check, so the server is still listed and its other tools still work.
	mcpPassThroughSchema string = `{"type":"object","additionalProperties":true}`
	// mcpPassThroughNote says why the schema of a tool is not shown in full.
	mcpPassThroughNote string = " (the schema is not checked here; the server checks the arguments)"
)

// mcpAction is one tool of a server as the integration offers it: the action the model calls and the tool the server runs.
type mcpAction struct {
	tool   string
	action models.IntegrationAction
}

// mcpActionsOf turns the tools of a server into integration actions. A tool the user marked as read is a read; every other tool is
// a write. The names are made safe and unique (see models.AssignActionNames). A schema this app cannot check is passed through as
// a schema that accepts any arguments, so one complex tool never fails the whole server.
func mcpActionsOf(server models.MCPServer, tools []models.MCPTool) ([]mcpAction, error) {
	if len(tools) > maxMCPToolsPerServer {
		tools = tools[:maxMCPToolsPerServer]
	}
	sorted := append([]models.MCPTool{}, tools...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Name < sorted[b].Name })
	originals := make([]string, len(sorted))
	for i, tool := range sorted {
		originals[i] = tool.Name
	}
	names := models.AssignActionNames(originals)
	out := make([]mcpAction, 0, len(sorted))
	for i, tool := range sorted {
		access := models.AccessWrite
		if server.IsRead(tool.Name) {
			access = models.AccessRead
		}
		action, err := newMCPAction(names[i], tool, access)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", names[i], err)
		}
		out = append(out, mcpAction{tool: tool.Name, action: action})
	}
	return out, nil
}

// newMCPAction builds the action of one tool. Its description is the server's text, cleaned and cut, or the action name when the
// server gave none. A schema the action cannot take is replaced by the pass-through schema, with a note in the description.
func newMCPAction(name string, tool models.MCPTool, access models.IntegrationAccess) (models.IntegrationAction, error) {
	description := cleanText(tool.Description)
	if description == "" {
		description = "MCP tool " + name
	}
	description = truncateRunes(description, maxMCPDescriptionRunes)
	action, err := models.NewIntegrationAction(name, description, access, tool.InputSchema)
	if err == nil {
		return action, nil
	}
	action, err = models.NewIntegrationAction(name, description+mcpPassThroughNote, access, json.RawMessage(mcpPassThroughSchema))
	if err != nil {
		return models.IntegrationAction{}, fmt.Errorf("pass-through schema of %s: %w", name, err)
	}
	return action, nil
}

// mcpIntegration is one enabled MCP server of a bot as an integration. Its tools were read when it was built; discoverErr says
// why they could not be read, and then the server is listed as not configured.
type mcpIntegration struct {
	server      models.MCPServer
	workdir     string
	client      outbound.MCPClient
	actions     []mcpAction
	discoverErr error
}

// ID is the server's stored id.
func (m *mcpIntegration) ID() string { return m.server.ID() }

// Name is the label the user gave the server.
func (m *mcpIntegration) Name() string { return m.server.Name() }

// Configured reports the discovery: a server whose tools could not be read is not configured, with the cause.
func (m *mcpIntegration) Configured(context.Context) (bool, error) {
	if m.discoverErr != nil {
		return false, m.discoverErr
	}
	return true, nil
}

// Actions returns the tools of the server as actions.
func (m *mcpIntegration) Actions() []models.IntegrationAction {
	out := make([]models.IntegrationAction, 0, len(m.actions))
	for _, item := range m.actions {
		out = append(out, item.action)
	}
	return out
}

// Secrets returns the token, the environment values and the URL when it has a query: the values the scrub removes.
func (m *mcpIntegration) Secrets(context.Context) ([]string, error) {
	return m.server.Secrets(), nil
}

// Resource is the fingerprint of the server: its identity, so editing the URL or the command invalidates the grants.
func (m *mcpIntegration) Resource(string, json.RawMessage) (string, error) {
	return m.server.Fingerprint(), nil
}

// Summary is the headline of a write: the action and the server, in the server's own name.
func (m *mcpIntegration) Summary(action string, _ json.RawMessage) (string, error) {
	return "Call " + action + " on the MCP server " + m.server.Name(), nil
}

// Execute calls the tool behind the action with the arguments as they were approved.
func (m *mcpIntegration) Execute(ctx context.Context, action string, args json.RawMessage) (string, error) {
	for _, item := range m.actions {
		if item.action.Name() == action {
			out, err := m.client.CallTool(ctx, m.server, m.workdir, item.tool, args)
			if err != nil {
				return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationFailed, err)
			}
			return out, nil
		}
	}
	return "", fmt.Errorf("%w: %q", berrors.ErrUnknownIntegrationAction, action)
}

// MCPIntegrations offers the enabled MCP servers of each bot as integrations. Each call reads the bot's servers and discovers their
// tools, so the list reflects the server as it is now; a server that cannot be reached does not stop the others.
type MCPIntegrations struct {
	servers   outbound.MCPServers
	client    outbound.MCPClient
	directory outbound.BotDirectory
}

var _ outbound.BotIntegrations = (*MCPIntegrations)(nil)

// NewMCPIntegrations builds the source on the store, the client and the verified bot directory.
func NewMCPIntegrations(servers outbound.MCPServers, client outbound.MCPClient, directory outbound.BotDirectory) *MCPIntegrations {
	return &MCPIntegrations{servers: servers, client: client, directory: directory}
}

// IntegrationsOf returns the enabled servers of the bot as integrations, or only the one only names. An id that is not an MCP id,
// or a server that does not exist or is disabled, adds nothing.
func (m *MCPIntegrations) IntegrationsOf(ctx context.Context, botID string, only string) ([]outbound.Integration, error) {
	var servers []models.MCPServer
	if only != "" {
		if !strings.HasPrefix(only, "mcp_") {
			return nil, nil
		}
		server, err := m.servers.GetMCPServer(ctx, botID, only)
		switch {
		case errors.Is(err, berrors.ErrMCPServerNotFound):
			return nil, nil
		case err != nil:
			return nil, fmt.Errorf("read MCP server %s: %w", only, err)
		}
		servers = []models.MCPServer{server}
	} else {
		listed, err := m.servers.ListMCPServers(ctx, botID)
		if err != nil {
			return nil, fmt.Errorf("list MCP servers: %w", err)
		}
		servers = listed
	}
	out := make([]outbound.Integration, 0, len(servers))
	for _, server := range servers {
		if server.Enabled() {
			out = append(out, m.discover(ctx, botID, server))
		}
	}
	return out, nil
}

// discover builds the integration of one server from its tools. A failure is kept on the integration, not returned.
func (m *MCPIntegrations) discover(ctx context.Context, botID string, server models.MCPServer) outbound.Integration {
	workdir, err := mcpWorkdir(ctx, m.directory, server, botID)
	if err != nil {
		return &mcpIntegration{server: server, discoverErr: err}
	}
	failed := func(cause error) outbound.Integration {
		return &mcpIntegration{server: server, workdir: workdir, client: m.client, discoverErr: cause}
	}
	tools, err := m.client.ListTools(ctx, server, workdir)
	if err != nil {
		return failed(fmt.Errorf("the server's tools cannot be read: %w", err))
	}
	actions, err := mcpActionsOf(server, tools)
	if err != nil {
		return failed(err)
	}
	return &mcpIntegration{server: server, workdir: workdir, client: m.client, actions: actions}
}
