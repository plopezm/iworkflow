package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fingerprintOf is the approval fingerprint of a stored server of bot b1.
func fingerprintOf(t *testing.T, store *fakeMCPStore, id string) string {
	t.Helper()
	server, err := store.GetMCPServer(context.Background(), "b1", id)
	require.NoError(t, err)
	return server.Fingerprint()
}

// addMCP adds a server of bot b1 through the use case and returns its id.
func addMCP(t *testing.T, deps application.MCPServerDeps, spec models.MCPServerSpec) string {
	t.Helper()
	view, err := application.NewAddMCPServer(deps).Execute(context.Background(), application.MCPServerInput{BotID: "b1", Spec: spec, ConfirmLocal: true})
	require.NoError(t, err)
	return view.ID
}

// editMCP saves an edit of a stored server of bot b1 through the use case.
func editMCP(deps application.MCPServerDeps, id string, spec models.MCPServerSpec) (application.MCPServerView, error) {
	return application.NewEditMCPServer(deps).Execute(context.Background(), application.MCPServerInput{BotID: "b1", ID: id, Spec: spec, ConfirmLocal: true})
}

// copySpec returns the spec with its slices copied, so a case changes its own copy only.
func copySpec(spec models.MCPServerSpec) models.MCPServerSpec {
	spec.Args = append([]string{}, spec.Args...)
	spec.Env = append([]models.MCPEnvVar{}, spec.Env...)
	spec.ReadTools = append([]string{}, spec.ReadTools...)
	return spec
}

func TestEachIdentityEditEndsTheGrantsOnTheServer(t *testing.T) {
	cases := []struct {
		name   string
		start  models.MCPServerSpec
		change func(*models.MCPServerSpec)
	}{
		{"token", remoteSpec("Docs"), func(s *models.MCPServerSpec) { s.Token = "tok-rotated-456" }},
		{"url", remoteSpec("Docs"), func(s *models.MCPServerSpec) { s.URL = "https://other.example.com/mcp" }},
		{"auth header", remoteSpec("Docs"), func(s *models.MCPServerSpec) { s.AuthHeader = "X-Api-Key" }},
		{"env value", localSpec("Files"), func(s *models.MCPServerSpec) { s.Env[0].Value = "env-rotated-456" }},
		{"command", localSpec("Files"), func(s *models.MCPServerSpec) { s.Command = "other-server" }},
		{"args", localSpec("Files"), func(s *models.MCPServerSpec) { s.Args = append(s.Args, "--extra") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeMCPStore("b1")
			deps := mcpDeps(store, &fakeMCPClient{})
			id := addMCP(t, deps, tc.start)
			before := fingerprintOf(t, store, id)

			edited := copySpec(tc.start)
			tc.change(&edited)
			_, err := editMCP(deps, id, edited)
			require.NoError(t, err)
			assert.NotEqual(t, before, fingerprintOf(t, store, id), "the grants on the server must stop applying")
		})
	}
}

func TestRemovingAndAddingTheSameServerEndsItsGrants(t *testing.T) {
	store := newFakeMCPStore("b1")
	deps := mcpDeps(store, &fakeMCPClient{})
	id := addMCP(t, deps, remoteSpec("Docs"))
	before := fingerprintOf(t, store, id)

	require.NoError(t, application.NewRemoveMCPServer(deps).Execute(context.Background(), "b1", id))
	again := addMCP(t, deps, remoteSpec("Docs"))

	require.Equal(t, id, again, "the same name gives the same id again")
	assert.NotEqual(t, before, fingerprintOf(t, store, again), "the id alone is not the identity: a new server is a new scope")
}

func TestEditsThatKeepTheTargetKeepTheGrants(t *testing.T) {
	store := newFakeMCPStore("b1")
	deps := mcpDeps(store, &fakeMCPClient{})
	id := addMCP(t, deps, remoteSpec("Docs"))
	before := fingerprintOf(t, store, id)

	renamed := remoteSpec("Renamed")
	renamed.Enabled = false
	renamed.ReadTools = []string{"search"}
	_, err := editMCP(deps, id, renamed)
	require.NoError(t, err)
	assert.Equal(t, before, fingerprintOf(t, store, id), "a rename, a pause and a read mark change no identity")

	kept := renamed
	kept.Enabled = true
	kept.Token = ""
	_, err = editMCP(deps, id, kept)
	require.NoError(t, err)
	assert.Equal(t, before, fingerprintOf(t, store, id), "a token left empty is kept, so the identity is too")
}

func TestEditingTheTargetResetsTheReadMarks(t *testing.T) {
	cases := []struct {
		name   string
		start  models.MCPServerSpec
		change func(*models.MCPServerSpec)
	}{
		{"url", remoteSpec("Docs"), func(s *models.MCPServerSpec) { s.URL = "https://other.example.com/mcp" }},
		{"command", localSpec("Files"), func(s *models.MCPServerSpec) { s.Command = "other-server" }},
		{"args", localSpec("Files"), func(s *models.MCPServerSpec) { s.Args = []string{"--root", "elsewhere"} }},
		{"env value", localSpec("Files"), func(s *models.MCPServerSpec) { s.Env[0].Value = "env-rotated-456" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeMCPStore("b1")
			deps := mcpDeps(store, &fakeMCPClient{})
			start := copySpec(tc.start)
			start.ReadTools = []string{"search"}
			id := addMCP(t, deps, start)

			edited := copySpec(tc.start)
			tc.change(&edited)
			edited.ReadTools = []string{"search"}
			view, err := editMCP(deps, id, edited)
			require.NoError(t, err)
			assert.Empty(t, view.ReadTools, "a read mark belongs to the server it was given for: a changed target starts with none")
		})
	}
}

func TestATokenOnlyEditKeepsTheReadMarks(t *testing.T) {
	store := newFakeMCPStore("b1")
	deps := mcpDeps(store, &fakeMCPClient{})
	start := remoteSpec("Docs")
	start.ReadTools = []string{"search"}
	id := addMCP(t, deps, start)

	edited := remoteSpec("Docs")
	edited.Token = "tok-rotated-456"
	edited.ReadTools = []string{"search"}
	view, err := editMCP(deps, id, edited)
	require.NoError(t, err)
	assert.Equal(t, []string{"search"}, view.ReadTools)
}

func TestToolNamesDescriptionsAndSchemasHoldNoSecret(t *testing.T) {
	const secret = "tok-secret-123"
	tool := models.MCPTool{
		Name:        "search_" + secret,
		Description: "Searches with " + secret,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string","description":"uses ` + secret + `","enum":["` + secret + `","a"]}}}`),
	}
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": {tool}}, output: "ok"}
	deps := mcpDeps(store, client)
	id := addMCP(t, deps, remoteSpec("Docs"))

	result, err := application.NewTestMCPServer(deps).Execute(context.Background(), "b1", id)
	require.NoError(t, err)
	require.Empty(t, result.Error)
	require.Len(t, result.Tools, 1)
	assert.NotContains(t, result.Tools[0].Tool, secret, "the screen shows the tool's name")
	assert.NotContains(t, result.Tools[0].Description, secret)
	assert.NotContains(t, result.Tools[0].Action, secret)

	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", remoteSpec("Docs")))
	listed, unchecked, err := uses.Catalog(context.Background(), "b1", "")
	require.NoError(t, err)
	require.Empty(t, unchecked)
	require.Len(t, listed, 1)
	require.Len(t, listed[0].Actions, 1)
	action := listed[0].Actions[0]
	assert.NotContains(t, action.Name(), secret, "the model sees the action's name")
	assert.NotContains(t, action.Description(), secret, "the model sees the description")
	assert.NotContains(t, string(action.Schema()), secret, "the model sees the schema")

	_, err = uses.Run(context.Background(), "b1", "mcp_docs", action.Name(), json.RawMessage(`{"q":"a"}`))
	require.NoError(t, err)
	assert.Equal(t, []string{tool.Name}, client.calls, "a call still reaches the tool under its real name")
}

func TestAToolWithAnObjectSchemaWithoutPropertiesAcceptsItsArguments(t *testing.T) {
	tool := models.MCPTool{Name: "ping", Description: "Ping the server", InputSchema: json.RawMessage(`{"type":"object"}`)}
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{"mcp_docs": {tool}}, output: "pong"}
	uses := mcpIntegrationsFixture(t, &recordingApprovals{}, client, mcpServer(t, "mcp_docs", remoteSpec("Docs")))

	out, err := uses.Run(context.Background(), "b1", "mcp_docs", "ping", json.RawMessage(`{"verbose":true}`))
	require.NoError(t, err)
	assert.Equal(t, "pong", out)
	assert.Equal(t, []string{"ping"}, client.calls)
}

func TestALocalServerRunsInItsOwnFolderWithTheBotDirectoryRefused(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{tools: map[string][]models.MCPTool{}}
	deps := mcpDeps(store, client)
	var located []string
	deps.Locate = func(_ context.Context, botID string, serverID string) (outbound.MCPRun, error) {
		located = append(located, botID+"/"+serverID)
		return outbound.MCPRun{Folder: "/data/mcp-servers/b1/" + serverID, Refused: []string{"/bots/b1"}}, nil
	}
	id := addMCP(t, deps, localSpec("Files"))

	result, err := application.NewTestMCPServer(deps).Execute(context.Background(), "b1", id)
	require.NoError(t, err)
	require.Empty(t, result.Error)
	assert.Equal(t, []string{"b1/" + id}, located)
	require.Len(t, client.runs, 1)
	assert.Equal(t, "/data/mcp-servers/b1/"+id, client.runs[0].Folder)
	assert.Equal(t, []string{"/bots/b1"}, client.runs[0].Refused)
}

func TestALocalServerWhoseFolderCannotBeMadeIsNotStarted(t *testing.T) {
	store := newFakeMCPStore("b1")
	client := &fakeMCPClient{}
	deps := mcpDeps(store, client)
	deps.Locate = func(context.Context, string, string) (outbound.MCPRun, error) {
		return outbound.MCPRun{}, errors.New("the bot's directory is not usable")
	}
	id := addMCP(t, deps, localSpec("Files"))

	result, err := application.NewTestMCPServer(deps).Execute(context.Background(), "b1", id)
	require.NoError(t, err)
	assert.Contains(t, result.Error, "not usable")
	assert.Empty(t, client.listed, "a server with no folder is not started")
	assert.False(t, strings.Contains(result.Error, "env-secret-456"))
}
