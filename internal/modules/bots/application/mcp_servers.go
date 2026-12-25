package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// MCPServerDeps are the ports the MCP server use cases need: the store, the client that reaches a server, and the verified
// directory of a bot, the working directory of a local server.
type MCPServerDeps struct {
	Servers   outbound.MCPServers
	Client    outbound.MCPClient
	Directory outbound.BotDirectory
}

// MCPServerInput is a server the user submits. ID names the server on an edit. An empty Spec.Token keeps the stored token on an
// edit, and ClearToken removes it. ConfirmLocal confirms a local command: it is needed to add one, and to change the command or
// the arguments of one.
type MCPServerInput struct {
	BotID        string
	ID           string
	Spec         models.MCPServerSpec
	ClearToken   bool
	ConfirmLocal bool
}

// MCPServerView is a server as the screen and the listing read it. It holds no secret: the token is reduced to HasToken and the
// environment values to their names.
type MCPServerView struct {
	ID         string
	Name       string
	Kind       models.MCPKind
	Enabled    bool
	URL        string
	AuthHeader string
	HasToken   bool
	Command    string
	Args       []string
	EnvNames   []string
	ReadTools  []string
}

// MCPToolView is one tool of a server as the test shows it: the tool's own name, the action name the bot calls it by, and whether
// it reads or writes.
type MCPToolView struct {
	Tool        string
	Action      string
	Access      string
	Description string
}

// MCPTestResult is the outcome of a test of a server: its tools when it answered, or the cause, scrubbed of its secrets.
type MCPTestResult struct {
	Tools []MCPToolView
	Error string
}

// ListMCPServers returns the servers of a bot.
type ListMCPServers struct{ deps MCPServerDeps }

// NewListMCPServers builds the use case.
func NewListMCPServers(deps MCPServerDeps) *ListMCPServers { return &ListMCPServers{deps: deps} }

// Execute returns the servers of the bot, without their secrets.
func (u *ListMCPServers) Execute(ctx context.Context, botID string) ([]MCPServerView, error) {
	servers, err := u.deps.Servers.ListMCPServers(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("list MCP servers: %w", err)
	}
	views := make([]MCPServerView, 0, len(servers))
	for _, server := range servers {
		views = append(views, viewOf(server))
	}
	return views, nil
}

// AddMCPServer saves a new server of a bot. A local command is saved only when it is confirmed.
type AddMCPServer struct{ deps MCPServerDeps }

// NewAddMCPServer builds the use case.
func NewAddMCPServer(deps MCPServerDeps) *AddMCPServer { return &AddMCPServer{deps: deps} }

// Execute validates the definition, picks an id unique in the bot and stores the server. Nothing is stored for a refused input.
func (u *AddMCPServer) Execute(ctx context.Context, input MCPServerInput) (MCPServerView, error) {
	if input.Spec.Kind == models.MCPLocal && !input.ConfirmLocal {
		return MCPServerView{}, berrors.ErrMCPLocalNotConfirmed
	}
	servers, err := u.deps.Servers.ListMCPServers(ctx, input.BotID)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("list MCP servers: %w", err)
	}
	if err := checkMCPNameFree(servers, input.Spec.Name, ""); err != nil {
		return MCPServerView{}, err
	}
	taken := takenMCPIDs(servers)
	id := models.NewMCPServerID(input.Spec.Name, func(candidate string) bool { return taken[candidate] })
	server, err := models.NewMCPServer(id, input.BotID, input.Spec)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
	}
	if err := u.deps.Servers.InsertMCPServer(ctx, server); err != nil {
		return MCPServerView{}, fmt.Errorf("save MCP server: %w", err)
	}
	return viewOf(server), nil
}

// EditMCPServer changes a server. The id stays, so the grants on its tools keep applying to the server they were given for, as
// long as its identity (URL, command, arguments) does not change. A token or an environment value left empty keeps the stored one.
type EditMCPServer struct{ deps MCPServerDeps }

// NewEditMCPServer builds the use case.
func NewEditMCPServer(deps MCPServerDeps) *EditMCPServer { return &EditMCPServer{deps: deps} }

// Execute validates the edited definition against the stored one and saves it. Changing a local command or its arguments, or
// making a server local, needs the confirmation.
func (u *EditMCPServer) Execute(ctx context.Context, input MCPServerInput) (MCPServerView, error) {
	stored, err := u.deps.Servers.GetMCPServer(ctx, input.BotID, input.ID)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("read MCP server: %w", err)
	}
	servers, err := u.deps.Servers.ListMCPServers(ctx, input.BotID)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("list MCP servers: %w", err)
	}
	if err := checkMCPNameFree(servers, input.Spec.Name, stored.ID()); err != nil {
		return MCPServerView{}, err
	}
	spec := input.Spec
	if spec.Kind == models.MCPRemote && stored.Kind() == models.MCPRemote && !input.ClearToken && spec.Token == "" {
		spec.Token = stored.Token()
		if spec.AuthHeader == "" {
			spec.AuthHeader = stored.AuthHeader()
		}
	}
	if input.ClearToken {
		spec.Token = ""
		spec.AuthHeader = ""
	}
	if spec.Kind == models.MCPLocal && stored.Kind() == models.MCPLocal {
		env, err := keepMCPEnvValues(spec.Env, stored.Env())
		if err != nil {
			return MCPServerView{}, err
		}
		spec.Env = env
	}
	if spec.Kind == models.MCPLocal && commandChanged(stored, spec) && !input.ConfirmLocal {
		return MCPServerView{}, berrors.ErrMCPLocalNotConfirmed
	}
	server, err := models.NewMCPServer(stored.ID(), stored.BotID(), spec)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
	}
	if err := u.deps.Servers.UpdateMCPServer(ctx, server); err != nil {
		return MCPServerView{}, fmt.Errorf("save MCP server: %w", err)
	}
	return viewOf(server), nil
}

// RemoveMCPServer deletes a server of a bot.
type RemoveMCPServer struct{ deps MCPServerDeps }

// NewRemoveMCPServer builds the use case.
func NewRemoveMCPServer(deps MCPServerDeps) *RemoveMCPServer { return &RemoveMCPServer{deps: deps} }

// Execute deletes the server. Its grants stop applying with it.
func (u *RemoveMCPServer) Execute(ctx context.Context, botID string, id string) error {
	if err := u.deps.Servers.DeleteMCPServer(ctx, botID, id); err != nil {
		return fmt.Errorf("remove MCP server: %w", err)
	}
	return nil
}

// TestMCPServer connects to a server and lists its tools, with whether each reads or writes. A server that cannot be reached is a
// result with its cause, not an error, so the screen can show why.
type TestMCPServer struct{ deps MCPServerDeps }

// NewTestMCPServer builds the use case.
func NewTestMCPServer(deps MCPServerDeps) *TestMCPServer { return &TestMCPServer{deps: deps} }

// Execute discovers the tools of the stored server and returns them, or the scrubbed cause of the failure.
func (u *TestMCPServer) Execute(ctx context.Context, botID string, id string) (MCPTestResult, error) {
	server, err := u.deps.Servers.GetMCPServer(ctx, botID, id)
	if err != nil {
		return MCPTestResult{}, fmt.Errorf("read MCP server: %w", err)
	}
	workdir, err := mcpWorkdir(ctx, u.deps.Directory, server, botID)
	if err != nil {
		return MCPTestResult{Error: newRedactor(server.Secrets()).cause(err)}, nil
	}
	tools, err := u.deps.Client.ListTools(ctx, server, workdir)
	if err != nil {
		return MCPTestResult{Error: newRedactor(server.Secrets()).cause(err)}, nil
	}
	actions, err := mcpActionsOf(server, tools)
	if err != nil {
		return MCPTestResult{Error: newRedactor(server.Secrets()).cause(err)}, nil
	}
	result := MCPTestResult{Tools: make([]MCPToolView, 0, len(actions))}
	for _, item := range actions {
		result.Tools = append(result.Tools, MCPToolView{
			Tool:        item.tool,
			Action:      item.action.Name(),
			Access:      string(item.action.Access()),
			Description: item.action.Description(),
		})
	}
	return result, nil
}

// viewOf is the screen's view of a server: everything but its secrets.
func viewOf(server models.MCPServer) MCPServerView {
	names := make([]string, 0, len(server.Env()))
	for _, item := range server.Env() {
		names = append(names, item.Name)
	}
	return MCPServerView{
		ID:         server.ID(),
		Name:       server.Name(),
		Kind:       server.Kind(),
		Enabled:    server.Enabled(),
		URL:        server.URL(),
		AuthHeader: server.AuthHeader(),
		HasToken:   server.HasToken(),
		Command:    server.Command(),
		Args:       server.Args(),
		EnvNames:   names,
		ReadTools:  server.ReadTools(),
	}
}

// checkMCPNameFree refuses a name another server of the bot already has, ignoring case; exceptID is the server being edited.
func checkMCPNameFree(servers []models.MCPServer, name string, exceptID string) error {
	wanted := strings.TrimSpace(name)
	for _, server := range servers {
		if server.ID() != exceptID && strings.EqualFold(server.Name(), wanted) {
			return fmt.Errorf("%w: another MCP server of this bot is named %q", berrors.ErrInvalidMCPServer, wanted)
		}
	}
	return nil
}

// takenMCPIDs is the set of the ids of the servers.
func takenMCPIDs(servers []models.MCPServer) map[string]bool {
	taken := make(map[string]bool, len(servers))
	for _, server := range servers {
		taken[server.ID()] = true
	}
	return taken
}

// keepMCPEnvValues fills each environment value left empty with the stored value of the same name. A name with no stored value
// needs one.
func keepMCPEnvValues(submitted []models.MCPEnvVar, stored []models.MCPEnvVar) ([]models.MCPEnvVar, error) {
	out := make([]models.MCPEnvVar, 0, len(submitted))
	for _, item := range submitted {
		if item.Value != "" {
			out = append(out, item)
			continue
		}
		value, found := "", false
		for _, old := range stored {
			if old.Name == item.Name {
				value, found = old.Value, true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("%w: the value of %s is required", berrors.ErrInvalidMCPServer, item.Name)
		}
		out = append(out, models.MCPEnvVar{Name: item.Name, Value: value})
	}
	return out, nil
}

// commandChanged reports whether a local server's command or arguments differ from the stored ones, or the server becomes local.
func commandChanged(stored models.MCPServer, spec models.MCPServerSpec) bool {
	if stored.Kind() != models.MCPLocal {
		return true
	}
	if strings.TrimSpace(spec.Command) != stored.Command() || len(spec.Args) != len(stored.Args()) {
		return true
	}
	for i, arg := range spec.Args {
		if arg != stored.Args()[i] {
			return true
		}
	}
	return false
}

// mcpWorkdir is the working directory of a server: the verified directory of the bot for a local server, none for a remote one.
func mcpWorkdir(ctx context.Context, directory outbound.BotDirectory, server models.MCPServer, botID string) (string, error) {
	if server.Kind() != models.MCPLocal {
		return "", nil
	}
	if directory == nil {
		return "", errors.New("the bot's directory is unknown")
	}
	dir, err := directory(ctx, botID)
	if err != nil {
		return "", fmt.Errorf("the bot's directory is not usable: %w", err)
	}
	return dir, nil
}
