package application

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// MCPServerDeps are the ports the MCP server use cases need: the store, the client that reaches a server, the locator that says
// where a local server runs, and the ids that give each definition a new revision.
type MCPServerDeps struct {
	Servers outbound.MCPServers
	Client  outbound.MCPClient
	Locate  outbound.MCPLocator
	IDs     outbound.IDGenerator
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
	if _, err := restoreRedactedQuery(input.Spec.URL, ""); err != nil {
		return MCPServerView{}, err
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
	// A new server gets a new revision, so a grant on an earlier server with the same name never applies to it.
	if server, err = server.WithRevision(u.deps.IDs.NewID()); err != nil {
		return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
	}
	if err := u.deps.Servers.InsertMCPServer(ctx, server); err != nil {
		return MCPServerView{}, fmt.Errorf("save MCP server: %w", err)
	}
	return viewOf(server), nil
}

// EditMCPServer changes a server. The id stays, but the grants on its tools apply only while its identity does not change: an edit
// that changes the target, the token, the auth header or an environment value gives the server a new revision, so those grants stop
// applying. A change of the target (kind, URL, command, arguments or environment) also clears the read marks. A token or an
// environment value left empty keeps the stored one,
// except that a token is not sent to another address: a new address needs the token again, or ClearToken. A new token wins over
// ClearToken. A query value the screen shows as redacted is restored from the stored URL, or refused when the address changed.
type EditMCPServer struct{ deps MCPServerDeps }

// NewEditMCPServer builds the use case.
func NewEditMCPServer(deps MCPServerDeps) *EditMCPServer { return &EditMCPServer{deps: deps} }

// Execute validates the edited definition against the stored one and saves it. Changing a local command, its arguments or its
// environment, or making a server local, needs the confirmation.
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
	if spec.URL, err = restoreRedactedQuery(spec.URL, stored.URL()); err != nil {
		return MCPServerView{}, err
	}
	if spec.Kind == models.MCPRemote && stored.Kind() == models.MCPRemote {
		if spec.Token == "" && !input.ClearToken {
			same := sameOrigin(stored.URL(), spec.URL)
			if !same && stored.HasToken() {
				return MCPServerView{}, fmt.Errorf("%w: the address changed, so the stored token is not sent there: give the token again or clear it", berrors.ErrInvalidMCPServer)
			}
			if same {
				spec.Token = stored.Token()
				if spec.AuthHeader == "" {
					spec.AuthHeader = stored.AuthHeader()
				}
			}
		}
		if input.ClearToken && spec.Token == "" {
			spec.AuthHeader = ""
		}
	}
	if spec.Kind == models.MCPLocal && stored.Kind() == models.MCPLocal {
		env, err := keepMCPEnvValues(spec.Env, stored.Env())
		if err != nil {
			return MCPServerView{}, err
		}
		spec.Env = env
	}
	if spec.Kind == models.MCPLocal && (commandChanged(stored, spec) || envChanged(stored.Env(), spec.Env)) && !input.ConfirmLocal {
		return MCPServerView{}, berrors.ErrMCPLocalNotConfirmed
	}
	server, err := models.NewMCPServer(stored.ID(), stored.BotID(), spec)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
	}
	if targetChanged(stored, server) {
		// The read marks name tools of the target they were given for; a changed target starts with none, so every tool is a write again.
		if server, err = server.WithReadTools(nil); err != nil {
			return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
		}
	}
	// Any change of the identity (the target, the token, the auth header or the environment values) is a new revision, so the grants
	// on the server stop applying; a change of the name, the enabled flag or the read marks keeps the revision.
	revision := stored.Revision()
	if identityChanged(stored, server) {
		revision = u.deps.IDs.NewID()
	}
	if server, err = server.WithRevision(revision); err != nil {
		return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
	}
	if err := u.deps.Servers.UpdateMCPServer(ctx, server); err != nil {
		return MCPServerView{}, fmt.Errorf("save MCP server: %w", err)
	}
	return viewOf(server), nil
}

// MarkMCPTools sets which tools of a server the user marked as read. Only the marks change: the definition, the token and the
// environment values stay as they are, so no confirmation is needed.
type MarkMCPTools struct{ deps MCPServerDeps }

// NewMarkMCPTools builds the use case.
func NewMarkMCPTools(deps MCPServerDeps) *MarkMCPTools { return &MarkMCPTools{deps: deps} }

// Execute stores the read marks of the server, the tool names it is given, without duplicates.
func (u *MarkMCPTools) Execute(ctx context.Context, botID string, id string, readTools []string) (MCPServerView, error) {
	stored, err := u.deps.Servers.GetMCPServer(ctx, botID, id)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("read MCP server: %w", err)
	}
	spec := specOf(stored)
	spec.ReadTools = readTools
	server, err := models.NewMCPServer(stored.ID(), stored.BotID(), spec)
	if err != nil {
		return MCPServerView{}, fmt.Errorf("check MCP server: %w", err)
	}
	if server, err = server.WithRevision(stored.Revision()); err != nil {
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
	run, err := mcpRunOf(ctx, u.deps.Locate, server, botID)
	if err != nil {
		return MCPTestResult{Error: newRedactor(server.Secrets()).cause(err)}, nil
	}
	tools, err := u.deps.Client.ListTools(ctx, server, run)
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
			Tool:        item.shown,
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
		URL:        models.RedactURL(server.URL()),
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

// specOf is the definition of a stored server, with its secrets, so a change of one field keeps the rest.
func specOf(server models.MCPServer) models.MCPServerSpec {
	return models.MCPServerSpec{
		Name: server.Name(), Kind: server.Kind(), Enabled: server.Enabled(), URL: server.URL(), AuthHeader: server.AuthHeader(),
		Token: server.Token(), Command: server.Command(), Args: server.Args(), Env: server.Env(), ReadTools: server.ReadTools(),
	}
}

// sameOrigin reports whether two URLs have the same scheme and host, port included: the token goes only to one origin.
func sameOrigin(a string, b string) bool {
	parsedA, errA := url.Parse(a)
	parsedB, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(parsedA.Scheme, parsedB.Scheme) && strings.EqualFold(parsedA.Host, parsedB.Host)
}

// restoreRedactedQuery restores each query value shown as redacted from the stored URL. The nth segment of a key stands for the nth
// stored segment of that key, so a value typed as it is can be added next to a hidden one. Two cases are refused, since the intent
// is ambiguous: a key with a hidden value that has fewer segments than stored (a value was removed, and which one is unknown), and a
// hidden value whose position has no stored segment. A refusal is also made when the origin changed.
func restoreRedactedQuery(submitted string, stored string) (string, error) {
	base, query, found := strings.Cut(submitted, "?")
	if !found || query == "" {
		return submitted, nil
	}
	_, storedQuery, _ := strings.Cut(stored, "?")
	// The stored segments of each key, in order. Empty segments count too, so a shown URL submitted unchanged is always the stored one.
	storedParts := map[string][]string{}
	for _, part := range strings.Split(storedQuery, "&") {
		storedParts[queryClass(part)] = append(storedParts[queryClass(part)], part)
	}
	segments := strings.Split(query, "&")
	submittedCount := map[string]int{}
	hiddenKeys := map[string]bool{}
	for _, part := range segments {
		submittedCount[queryClass(part)]++
		if isHiddenSegment(part) {
			hiddenKeys[queryClass(part)] = true
		}
	}
	hidden := map[string]int{}
	for _, part := range segments {
		if isHiddenSegment(part) {
			hidden[queryClass(part)]++
		}
	}
	for class := range hiddenKeys {
		// With a different number of values, the hidden ones are unambiguous only when every stored value is kept.
		changed := submittedCount[class] != len(storedParts[class])
		if submittedCount[class] < len(storedParts[class]) || (changed && hidden[class] != len(storedParts[class])) {
			return "", fmt.Errorf("%w: the query key %s has %d values stored and %d submitted: give every value of it again", berrors.ErrInvalidMCPServer, classLabel(class), len(storedParts[class]), submittedCount[class])
		}
	}
	seen := map[string]int{}
	for i, part := range segments {
		class := queryClass(part)
		n := seen[class]
		seen[class]++
		if !isHiddenSegment(part) {
			continue
		}
		if n >= len(storedParts[class]) || !sameOrigin(stored, submitted) {
			return "", fmt.Errorf("%w: the query value of %s is not stored for this address: give it again", berrors.ErrInvalidMCPServer, classLabel(class))
		}
		segments[i] = storedParts[class][n]
	}
	return base + "?" + strings.Join(segments, "&"), nil
}

// queryClass is the key of a query segment. A segment with no '=' has no key: its value is the whole segment, and the segments with no
// key are one class.
func queryClass(part string) string {
	key, _, hasValue := strings.Cut(part, "=")
	if !hasValue {
		return ""
	}
	return key
}

// isHiddenSegment reports whether a query segment shows its value as redacted: `key=redacted`, or `redacted` on its own.
func isHiddenSegment(part string) bool {
	_, value, hasValue := strings.Cut(part, "=")
	if !hasValue {
		return part == models.RedactedQueryValue
	}
	return value == models.RedactedQueryValue
}

// classLabel names a query class for a message.
func classLabel(class string) string {
	if class == "" {
		return "without a key"
	}
	return class
}

// envChanged reports whether the environment differs from the stored one, in a name or in a value.
func envChanged(stored []models.MCPEnvVar, submitted []models.MCPEnvVar) bool {
	if len(stored) != len(submitted) {
		return true
	}
	values := make(map[string]string, len(stored))
	for _, item := range stored {
		values[item.Name] = item.Value
	}
	for _, item := range submitted {
		if value, ok := values[item.Name]; !ok || value != item.Value {
			return true
		}
	}
	return false
}

// targetChanged reports whether an edit changes where the server runs or what it reaches: its kind, its URL with the values of its
// query, its command, its arguments or its environment values. A changed target starts with no read marks.
func targetChanged(stored models.MCPServer, next models.MCPServer) bool {
	return stored.Kind() != next.Kind() || stored.URL() != next.URL() || stored.Command() != next.Command() ||
		!sameStrings(stored.Args(), next.Args()) || envChanged(stored.Env(), next.Env())
}

// identityChanged reports whether an edit changes what the server is or what it is given: its target, its auth header or its token.
// A change of identity ends the grants on the server, whatever it is (see models.MCPServer.Fingerprint).
func identityChanged(stored models.MCPServer, next models.MCPServer) bool {
	return targetChanged(stored, next) || stored.AuthHeader() != next.AuthHeader() || stored.Token() != next.Token()
}

// sameStrings reports whether two lists hold the same strings in the same order.
func sameStrings(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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

// mcpRunOf is where a server runs: the locator's run for a local server, none for a remote one.
func mcpRunOf(ctx context.Context, locate outbound.MCPLocator, server models.MCPServer, botID string) (outbound.MCPRun, error) {
	if server.Kind() != models.MCPLocal {
		return outbound.MCPRun{}, nil
	}
	if locate == nil {
		return outbound.MCPRun{}, errors.New("the server's folder is unknown")
	}
	run, err := locate(ctx, botID, server.ID())
	if err != nil {
		return outbound.MCPRun{}, fmt.Errorf("the server cannot run: %w", err)
	}
	return run, nil
}
