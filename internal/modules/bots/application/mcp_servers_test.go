package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fakeMCPStore keeps the MCP servers of the bots it knows. A server of a bot that is not known cannot be inserted.
type fakeMCPStore struct {
	bots    map[string]bool
	servers []models.MCPServer
}

func newFakeMCPStore(bots ...string) *fakeMCPStore {
	store := &fakeMCPStore{bots: map[string]bool{}}
	for _, id := range bots {
		store.bots[id] = true
	}
	return store
}

func (f *fakeMCPStore) index(botID string, id string) int {
	for i, server := range f.servers {
		if server.BotID() == botID && server.ID() == id {
			return i
		}
	}
	return -1
}

func (f *fakeMCPStore) ListMCPServers(_ context.Context, botID string) ([]models.MCPServer, error) {
	var out []models.MCPServer
	for _, server := range f.servers {
		if server.BotID() == botID {
			out = append(out, server)
		}
	}
	return out, nil
}

func (f *fakeMCPStore) GetMCPServer(_ context.Context, botID string, id string) (models.MCPServer, error) {
	if i := f.index(botID, id); i >= 0 {
		return f.servers[i], nil
	}
	return models.MCPServer{}, berrors.ErrMCPServerNotFound
}

func (f *fakeMCPStore) InsertMCPServer(_ context.Context, server models.MCPServer) error {
	if !f.bots[server.BotID()] {
		return berrors.ErrBotNotFound
	}
	f.servers = append(f.servers, server)
	return nil
}

func (f *fakeMCPStore) UpdateMCPServer(_ context.Context, server models.MCPServer) error {
	i := f.index(server.BotID(), server.ID())
	if i < 0 {
		return berrors.ErrMCPServerNotFound
	}
	f.servers[i] = server
	return nil
}

func (f *fakeMCPStore) DeleteMCPServer(_ context.Context, botID string, id string) error {
	i := f.index(botID, id)
	if i < 0 {
		return berrors.ErrMCPServerNotFound
	}
	f.servers = append(f.servers[:i], f.servers[i+1:]...)
	return nil
}

// fakeMCPClient answers the discovery and the calls. tools and errs are keyed by server id; calls records every tool call.
type fakeMCPClient struct {
	tools   map[string][]models.MCPTool
	errs    map[string]error
	output  string
	listed  []string
	calls   []string
	argsOut [][]byte
	runs    []outbound.MCPRun
}

func (c *fakeMCPClient) ListTools(_ context.Context, server models.MCPServer, run outbound.MCPRun) ([]models.MCPTool, error) {
	c.listed = append(c.listed, server.ID())
	c.runs = append(c.runs, run)
	if err := c.errs[server.ID()]; err != nil {
		return nil, err
	}
	return c.tools[server.ID()], nil
}

func (c *fakeMCPClient) CallTool(_ context.Context, _ models.MCPServer, run outbound.MCPRun, tool string, args json.RawMessage) (string, error) {
	c.calls = append(c.calls, tool)
	c.runs = append(c.runs, run)
	c.argsOut = append(c.argsOut, append([]byte(nil), args...))
	return c.output, nil
}

// mcpRevisions gives each new identifier the next number, so every revision is new.
type mcpRevisions struct{ n int }

// NewID returns the next revision.
func (s *mcpRevisions) NewID() string {
	s.n++
	return fmt.Sprintf("rev-%d", s.n)
}

// fakeLocate places a local server in its own folder under /data, with the bot directory refused.
func fakeLocate(_ context.Context, _ string, serverID string) (outbound.MCPRun, error) {
	return outbound.MCPRun{Folder: "/data/mcp-servers/b1/" + serverID, Refused: []string{"/bots/b1"}}, nil
}

// mcpDeps wires the MCP server use cases on the fakes.
func mcpDeps(store *fakeMCPStore, client *fakeMCPClient) application.MCPServerDeps {
	return application.MCPServerDeps{
		Servers: store,
		Client:  client,
		Locate:  fakeLocate,
		IDs:     &mcpRevisions{},
	}
}

// remoteSpec is a remote server with a token; the tests change one field at a time.
func remoteSpec(name string) models.MCPServerSpec {
	return models.MCPServerSpec{Name: name, Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp", Token: "tok-secret-123"}
}

// localSpec is a local server with one secret environment value.
func localSpec(name string) models.MCPServerSpec {
	return models.MCPServerSpec{
		Name: name, Kind: models.MCPLocal, Enabled: true, Command: "fs-server", Args: []string{"--root", "docs"},
		Env: []models.MCPEnvVar{{Name: "API_KEY", Value: "env-secret-456"}},
	}
}

func TestAddLocalServerNeedsConfirmation(t *testing.T) {
	store := newFakeMCPStore("b1")
	add := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{}))

	_, err := add.Execute(context.Background(), application.MCPServerInput{BotID: "b1", Spec: localSpec("Files")})
	require.ErrorIs(t, err, berrors.ErrMCPLocalNotConfirmed)
	assert.Empty(t, store.servers, "a local command that is not confirmed is not saved")

	view, err := add.Execute(context.Background(), application.MCPServerInput{BotID: "b1", Spec: localSpec("Files"), ConfirmLocal: true})
	require.NoError(t, err)
	assert.Equal(t, "mcp_files", view.ID)
	assert.Len(t, store.servers, 1)
}

func TestAddRefusesAnotherServerWithTheSameName(t *testing.T) {
	store := newFakeMCPStore("b1")
	add := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{}))
	_, err := add.Execute(context.Background(), application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)

	_, err = add.Execute(context.Background(), application.MCPServerInput{BotID: "b1", Spec: remoteSpec("docs")})
	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer)
	assert.Len(t, store.servers, 1)
}

func TestAddToAnUnknownBotFails(t *testing.T) {
	store := newFakeMCPStore()
	add := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{}))
	_, err := add.Execute(context.Background(), application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.ErrorIs(t, err, berrors.ErrBotNotFound)
	assert.Empty(t, store.servers)
}

func TestViewsNeverCarryTheSecrets(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	_, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)
	_, err = application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: localSpec("Files"), ConfirmLocal: true})
	require.NoError(t, err)

	views, err := application.NewListMCPServers(mcpDeps(store, client)).Execute(context.Background(), "b1")
	require.NoError(t, err)
	require.Len(t, views, 2)
	raw, err := json.Marshal(views)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "tok-secret-123")
	assert.NotContains(t, string(raw), "env-secret-456")
	for _, view := range views {
		if view.Kind == models.MCPRemote {
			assert.True(t, view.HasToken)
		} else {
			assert.Equal(t, []string{"API_KEY"}, view.EnvNames, "the names of the environment are shown, not the values")
		}
	}
}

func TestEditKeepsTheTokenWhenItIsLeftEmpty(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)

	edited := remoteSpec("Docs renamed")
	edited.Token = ""
	view, err := application.NewEditMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: edited})
	require.NoError(t, err)
	assert.Equal(t, added.ID, view.ID, "renaming keeps the id, so the grants on the server still apply")
	assert.True(t, view.HasToken)
	stored, err := store.GetMCPServer(context.Background(), "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "tok-secret-123", stored.Token())
}

func TestEditClearsTheTokenOnRequest(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)

	cleared := remoteSpec("Docs")
	cleared.Token = ""
	view, err := application.NewEditMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: cleared, ClearToken: true})
	require.NoError(t, err)
	assert.False(t, view.HasToken)
}

func TestEditKeepsAnEnvValueWhenItIsLeftEmptyAndRefusesANewNameWithoutOne(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: localSpec("Files"), ConfirmLocal: true})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, client))

	kept := localSpec("Files")
	kept.Env = []models.MCPEnvVar{{Name: "API_KEY", Value: ""}}
	_, err = edit.Execute(context.Background(), application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: kept})
	require.NoError(t, err)
	stored, err := store.GetMCPServer(context.Background(), "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "env-secret-456", stored.Env()[0].Value)

	newName := localSpec("Files")
	newName.Env = []models.MCPEnvVar{{Name: "OTHER", Value: ""}}
	_, err = edit.Execute(context.Background(), application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: newName})
	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer, "a name that had no value needs one")
}

func TestEditingTheCommandNeedsConfirmation(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: localSpec("Files"), ConfirmLocal: true})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, client))

	moved := localSpec("Files")
	moved.Command = "other-server"
	moved.Env = []models.MCPEnvVar{{Name: "API_KEY", Value: ""}}
	_, err = edit.Execute(context.Background(), application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: moved})
	require.ErrorIs(t, err, berrors.ErrMCPLocalNotConfirmed)
	stored, err := store.GetMCPServer(context.Background(), "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "fs-server", stored.Command(), "a refused edit changes nothing")

	_, err = edit.Execute(context.Background(), application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: moved, ConfirmLocal: true})
	require.NoError(t, err)
}

func TestEditOfAnUnknownServerIsNotFound(t *testing.T) {
	store := newFakeMCPStore("b1")
	_, err := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", ID: "mcp_missing", Spec: remoteSpec("Docs")})
	require.ErrorIs(t, err, berrors.ErrMCPServerNotFound)
}

func TestRemoveDeletesTheServer(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)

	require.NoError(t, application.NewRemoveMCPServer(mcpDeps(store, client)).Execute(context.Background(), "b1", added.ID))
	assert.Empty(t, store.servers)
	require.ErrorIs(t, application.NewRemoveMCPServer(mcpDeps(store, client)).Execute(context.Background(), "b1", added.ID),
		berrors.ErrMCPServerNotFound)
}

func TestTestReportsEachToolAsReadOrWrite(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": {
		{Name: "search", Description: "Search the docs"},
		{Name: "Delete item", Description: "Delete an item"},
	}}}
	spec := remoteSpec("Docs")
	spec.ReadTools = []string{"search"}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)

	result, err := application.NewTestMCPServer(mcpDeps(store, client)).Execute(context.Background(), "b1", added.ID)
	require.NoError(t, err)
	assert.Empty(t, result.Error)
	require.Len(t, result.Tools, 2)
	access := map[string]string{}
	actions := map[string]string{}
	for _, tool := range result.Tools {
		access[tool.Tool] = tool.Access
		actions[tool.Tool] = tool.Action
		assert.True(t, models.ValidIntegrationName(tool.Action), tool.Action)
	}
	assert.Equal(t, "read", access["search"])
	assert.Equal(t, "write", access["Delete item"])
	assert.True(t, strings.HasPrefix(actions["Delete item"], "delete_item_"), "a name that is not valid as it is keeps its cleaned form and a hash of its own name")
}

func TestTestReportsAFailureWithoutTheSecrets(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{errs: map[string]error{"mcp_docs": errors.New("auth refused for tok-secret-123")}}
	added, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)

	result, err := application.NewTestMCPServer(mcpDeps(store, client)).Execute(context.Background(), "b1", added.ID)
	require.NoError(t, err, "a server that cannot be reached is a result, not a failure of the screen")
	assert.NotEmpty(t, result.Error)
	assert.False(t, strings.Contains(result.Error, "tok-secret-123"), result.Error)
	assert.Empty(t, result.Tools)
}

func TestListShowsTheServersOfTheBotOnly(t *testing.T) {
	store := newFakeMCPStore("b1", "b2")
	client := &fakeMCPClient{}
	_, err := application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)
	_, err = application.NewAddMCPServer(mcpDeps(store, client)).Execute(context.Background(),
		application.MCPServerInput{BotID: "b2", Spec: remoteSpec("Other")})
	require.NoError(t, err)

	views, err := application.NewListMCPServers(mcpDeps(store, client)).Execute(context.Background(), "b1")
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.Equal(t, "Docs", views[0].Name)
}
