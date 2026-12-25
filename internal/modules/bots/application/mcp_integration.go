package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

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
	// mcpDiscoverBudget bounds the discovery of all the servers of one bot in one listing: a server that does not answer does not
	// make the next ones wait their own full time.
	mcpDiscoverBudget time.Duration = 60 * time.Second
	// mcpPassThroughSchema accepts any arguments: the server checks them. It is used when the schema of a tool is not one this app
	// can check, so the server is still listed and its other tools still work.
	mcpPassThroughSchema string = `{"type":"object","additionalProperties":true}`
	// mcpPassThroughNote says why the schema of a tool is not shown in full.
	mcpPassThroughNote string = " (the schema is not checked here; the server checks the arguments)"
)

// mcpAction is one tool of a server as the integration offers it: the action the model calls, the tool the server runs, and the
// name the tool is shown by, scrubbed of the server's secrets.
type mcpAction struct {
	tool   string
	shown  string
	action models.IntegrationAction
}

// mcpTool is a tool of a server with the name shown for it.
type mcpTool struct {
	tool  models.MCPTool
	label string
}

// mcpActionsOf turns the tools of a server into integration actions. The names, descriptions and schemas are scrubbed of the
// server's secrets before the model or the screen sees them; the call still sends the tool's own name. A tool is a read only when
// the user marked its shown name as read and no other tool shows that name. Every other tool is a write. The action names are made
// safe and unique (see models.AssignActionNames). A schema this app cannot check is passed through as a schema that accepts any
// arguments, so one complex tool never fails the whole server.
func mcpActionsOf(server models.MCPServer, tools []models.MCPTool) ([]mcpAction, error) {
	scrub := newRedactor(server.Secrets())
	items := make([]mcpTool, 0, len(tools))
	for _, tool := range tools {
		items = append(items, mcpTool{tool: tool, label: scrub.text(tool.Name)})
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].label < items[b].label })
	// The cap applies after the sort, so the tools kept do not depend on the order the server listed them in.
	if len(items) > maxMCPToolsPerServer {
		items = items[:maxMCPToolsPerServer]
	}
	labels := make([]string, len(items))
	shownBy := make(map[string]int, len(items))
	for i, item := range items {
		labels[i] = item.label
		shownBy[item.label]++
	}
	names := models.AssignActionNames(labels)
	out := make([]mcpAction, 0, len(items))
	for i, item := range items {
		access := models.AccessWrite
		if shownBy[item.label] == 1 && server.IsRead(item.label) {
			access = models.AccessRead
		}
		action, err := newMCPAction(names[i], item.tool, scrub, access)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", names[i], err)
		}
		out = append(out, mcpAction{tool: item.tool.Name, shown: item.label, action: action})
	}
	return out, nil
}

// newMCPAction builds the action of one tool. Its description is the server's text, scrubbed, cleaned and cut, or the action name
// when the server gave none. The schema is scrubbed too. A schema the action cannot take is replaced by the pass-through schema,
// with a note in the description.
func newMCPAction(name string, tool models.MCPTool, scrub redactor, access models.IntegrationAccess) (models.IntegrationAction, error) {
	description := cleanText(scrub.text(tool.Description))
	if description == "" {
		description = "MCP tool " + name
	}
	description = truncateRunes(description, maxMCPDescriptionRunes)
	action, err := models.NewIntegrationAction(name, description, access, scrubSchema(scrub, tool.InputSchema))
	if err == nil {
		return action, nil
	}
	action, err = models.NewIntegrationAction(name, description+mcpPassThroughNote, access, json.RawMessage(mcpPassThroughSchema))
	if err != nil {
		return models.IntegrationAction{}, fmt.Errorf("pass-through schema of %s: %w", name, err)
	}
	return action, nil
}

// scrubSchema returns a schema with every key and string of it scrubbed of the server's secrets, so a value the schema carries (an
// enum, a default, a description) never reaches the model. It returns nothing when the schema is not JSON, which the action then
// refuses.
func scrubSchema(scrub redactor, raw json.RawMessage) json.RawMessage {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	encoded, err := json.Marshal(scrubValue(scrub, value))
	if err != nil {
		return nil
	}
	return encoded
}

// schemaKeywords are the keys a JSON Schema uses for its own structure. They are kept as they are: a short secret that is part of
// one of them would otherwise corrupt the schema, and the keywords name no secret.
var schemaKeywords = map[string]bool{
	"$defs": true, "$ref": true, "$schema": true, "additionalProperties": true, "allOf": true, "anyOf": true, "const": true,
	"contains": true, "default": true, "definitions": true, "dependentRequired": true, "description": true, "enum": true,
	"examples": true, "exclusiveMaximum": true, "exclusiveMinimum": true, "format": true, "items": true, "maxItems": true,
	"maxLength": true, "maxProperties": true, "maximum": true, "minItems": true, "minLength": true, "minProperties": true,
	"minimum": true, "multipleOf": true, "not": true, "nullable": true, "oneOf": true, "pattern": true,
	"patternProperties": true, "prefixItems": true, "properties": true, "required": true, "title": true, "type": true,
	"uniqueItems": true,
}

// minNumericSecret is the length from which a number of a schema that equals a secret is taken to be that secret.
const minNumericSecret int = 4

// scrubValue is a decoded JSON value with every key and string scrubbed (see scrubSchema). A numeric
// secret in a default or an enum is removed too; the keywords of a schema are not scrubbed as keys (see schemaKeywords).
func scrubValue(scrub redactor, value any) any {
	switch typed := value.(type) {
	case string:
		return scrub.text(typed)
	case json.Number:
		// A number is replaced only when it is a whole secret, long enough to be one: a short value would match ordinary
		// limits and choices, and leave the schema invalid.
		if len(typed) >= minNumericSecret && slices.Contains(scrub.secrets, string(typed)) {
			return redactedText
		}
		return typed
	case []any:
		for i := range typed {
			typed[i] = scrubValue(scrub, typed[i])
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			name := key
			if !schemaKeywords[key] {
				name = scrub.text(key)
			}
			out[name] = scrubValue(scrub, item)
		}
		return out
	default:
		return value
	}
}

// mcpIntegration is one enabled MCP server of a bot as an integration. Its tools were read when it was built; discoverErr says
// why they could not be read, and then the server is listed as not configured.
type mcpIntegration struct {
	server      models.MCPServer
	run         outbound.MCPRun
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
			out, err := m.client.CallTool(ctx, m.server, m.run, item.tool, args)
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
	servers outbound.MCPServers
	client  outbound.MCPClient
	locate  outbound.MCPLocator
}

var _ outbound.BotIntegrations = (*MCPIntegrations)(nil)

// NewMCPIntegrations builds the source on the store, the client and the locator of the local servers.
func NewMCPIntegrations(servers outbound.MCPServers, client outbound.MCPClient, locate outbound.MCPLocator) *MCPIntegrations {
	return &MCPIntegrations{servers: servers, client: client, locate: locate}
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
	// One budget covers the discovery of every server in this listing.
	ctx, cancel := context.WithTimeout(ctx, mcpDiscoverBudget)
	defer cancel()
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
	if err := ctx.Err(); err != nil {
		return &mcpIntegration{server: server, discoverErr: fmt.Errorf("the server's tools were not asked for, the time to read them is spent: %w", err)}
	}
	run, err := mcpRunOf(ctx, m.locate, server, botID)
	if err != nil {
		return &mcpIntegration{server: server, discoverErr: err}
	}
	failed := func(cause error) outbound.Integration {
		return &mcpIntegration{server: server, run: run, client: m.client, discoverErr: cause}
	}
	tools, err := m.client.ListTools(ctx, server, run)
	if err != nil {
		return failed(fmt.Errorf("the server's tools cannot be read: %w", err))
	}
	actions, err := mcpActionsOf(server, tools)
	if err != nil {
		return failed(err)
	}
	return &mcpIntegration{server: server, run: run, client: m.client, actions: actions}
}
