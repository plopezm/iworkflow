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

// addRemote stores the docs server with its token and returns its id.
func addRemote(t *testing.T, store *fakeMCPStore) string {
	t.Helper()
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(context.Background(),
		application.MCPServerInput{BotID: "b1", Spec: remoteSpec("Docs")})
	require.NoError(t, err)
	return added.ID
}

// A new address of a remote server does not keep the stored token: the token is given again, or cleared.
func TestEditRefusesANewAddressUntilTheTokenIsGivenOrCleared(t *testing.T) {
	ctx := context.Background()
	stored0 := remoteSpec("Docs")
	store := newFakeMCPStore("b1")
	id := addRemote(t, store)
	edit := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{}))

	moved := remoteSpec("Docs")
	moved.URL = "https://other.example.com/mcp"
	moved.Token = ""
	_, err := edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: id, Spec: moved})
	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer)
	stored, err := store.GetMCPServer(ctx, "b1", id)
	require.NoError(t, err)
	assert.Equal(t, stored0.URL, stored.URL(), "a refused edit changes nothing")
	assert.Equal(t, stored0.Token, stored.Token())

	view, err := edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: id, Spec: moved, ClearToken: true})
	require.NoError(t, err)
	assert.False(t, view.HasToken, "the token is cleared on request")

	fresh := newFakeMCPStore("b1")
	freshID := addRemote(t, fresh)
	retyped := remoteSpec("Docs")
	retyped.URL = "https://other.example.com/mcp"
	retyped.Token = "tok-new-999"
	_, err = application.NewEditMCPServer(mcpDeps(fresh, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", ID: freshID, Spec: retyped})
	require.NoError(t, err)
	kept, err := fresh.GetMCPServer(ctx, "b1", freshID)
	require.NoError(t, err)
	assert.Equal(t, "tok-new-999", kept.Token(), "a new token is stored for the new address")
}

// A new token wins over ClearToken: the old token is not kept, and the new one is not thrown away.
func TestClearTokenWithANewTokenKeepsTheNewToken(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	id := addRemote(t, store)
	spec := remoteSpec("Docs")
	spec.Token = "tok-new-999"
	view, err := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx,
		application.MCPServerInput{BotID: "b1", ID: id, Spec: spec, ClearToken: true})
	require.NoError(t, err)
	assert.True(t, view.HasToken)
	stored, err := store.GetMCPServer(ctx, "b1", id)
	require.NoError(t, err)
	assert.Equal(t, "tok-new-999", stored.Token())
}

// Changing an environment name or value of a local server needs the same confirmation as its command.
func TestEditChangingAnEnvValueOrNameNeedsConfirmation(t *testing.T) {
	ctx := context.Background()
	storedEnv := localSpec("Files").Env[0].Value
	store := newFakeMCPStore("b1")
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx,
		application.MCPServerInput{BotID: "b1", Spec: localSpec("Files"), ConfirmLocal: true})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{}))

	changed := localSpec("Files")
	changed.Env = []models.MCPEnvVar{{Name: "API_KEY", Value: "new-value-1"}}
	_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: changed})
	require.ErrorIs(t, err, berrors.ErrMCPLocalNotConfirmed, "a new value needs the confirmation")

	renamed := localSpec("Files")
	renamed.Env = []models.MCPEnvVar{{Name: "OTHER_KEY", Value: "x-value"}}
	_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: renamed})
	require.ErrorIs(t, err, berrors.ErrMCPLocalNotConfirmed, "a new name needs the confirmation")

	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, storedEnv, stored.Env()[0].Value, "a refused edit changes nothing")

	_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: changed, ConfirmLocal: true})
	require.NoError(t, err)
}

// The view of a URL with a query shows the query values redacted, and an edit that keeps the shown URL keeps the stored one.
func TestViewsRedactTheQueryValuesOfAURL(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.Token = ""
	spec.URL = "https://mcp.example.com/mcp?api_key=sek-query-789&room=general"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)
	assert.NotContains(t, added.URL, "sek-query-789", "the add view carries no query value")

	views, err := application.NewListMCPServers(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, "b1")
	require.NoError(t, err)
	require.Len(t, views, 1)
	raw, err := json.Marshal(views)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "sek-query-789")
	assert.NotContains(t, string(raw), "general")

	kept := remoteSpec("Docs")
	kept.Token = ""
	kept.URL = views[0].URL
	_, err = application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: kept})
	require.NoError(t, err)
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, spec.URL, stored.URL(), "the shown URL is not a change: the stored query stays")
}

// Marking tools as read changes only the marks: the stored values of the environment and the command stay.
func TestMarkMCPToolsChangesOnlyTheReadMarks(t *testing.T) {
	ctx := context.Background()
	storedEnv := localSpec("Files").Env[0].Value
	store := newFakeMCPStore("b1")
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx,
		application.MCPServerInput{BotID: "b1", Spec: localSpec("Files"), ConfirmLocal: true})
	require.NoError(t, err)

	view, err := application.NewMarkMCPTools(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, "b1", added.ID, []string{"list_files", "list_files"})
	require.NoError(t, err)
	assert.Equal(t, []string{"list_files"}, view.ReadTools)
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, storedEnv, stored.Env()[0].Value)
	assert.Equal(t, "fs-server", stored.Command())

	_, err = application.NewMarkMCPTools(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, "b1", "mcp_nope", nil)
	assert.ErrorIs(t, err, berrors.ErrMCPServerNotFound)
}

func TestPlaceholderQueryValuesAreRestoredOrRefused(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.URL = "https://mcp.example.com/mcp?api_key=sek-query-789&k=first&room=general&k=second"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{}))
	edited := remoteSpec("Docs")
	edited.URL, edited.Token = "https://mcp.example.com/v2/mcp?api_key=redacted&k=redacted&room=redacted&k=redacted&extra=1", ""
	_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: edited})
	require.NoError(t, err)
	kept, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "https://mcp.example.com/v2/mcp?api_key=sek-query-789&k=first&room=general&k=second&extra=1", kept.URL())
	for _, raw := range []string{
		"https://mcp.example.com/v2/mcp?api_key=redacted&new=redacted",
		"https://mcp.example.com/v2/mcp?k=redacted&k=redacted&k=redacted",
		"https://other.example.com/mcp?api_key=redacted",
	} {
		refused := remoteSpec("Docs")
		refused.URL, refused.Token = raw, "tok-new-999"
		_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: refused})
		require.ErrorIs(t, err, berrors.ErrInvalidMCPServer, raw)
	}
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, kept.URL(), stored.URL())
	_, err = application.NewAddMCPServer(mcpDeps(newFakeMCPStore("b1"), &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: models.MCPServerSpec{Name: "Other", Kind: models.MCPRemote, URL: "https://mcp.example.com/mcp?api_key=redacted"}})
	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer)
}

// A shown URL submitted unchanged keeps the stored one, empty segments included, and a new value of a repeated key does not
// take the place of the other one.
func TestPlaceholderQueryValuesFollowTheirPosition(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.URL = "https://mcp.example.com/mcp?api_key=sek-1&&k=first&k=second&"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{}))
	submit := func(url string) string {
		edited := remoteSpec("Docs")
		edited.URL, edited.Token = url, ""
		_, editErr := edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: edited})
		require.NoError(t, editErr)
		kept, getErr := store.GetMCPServer(ctx, "b1", added.ID)
		require.NoError(t, getErr)
		return kept.URL()
	}

	assert.Equal(t, spec.URL, submit(models.RedactURL(spec.URL)))
	assert.Equal(t, "https://mcp.example.com/mcp?k=new&k=second", submit("https://mcp.example.com/mcp?k=new&k=redacted"))
}
