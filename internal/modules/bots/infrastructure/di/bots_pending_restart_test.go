package di_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// scriptedModel answers each chat request with the next reply, in order, as an OpenAI-compatible server does.
func scriptedModel(t *testing.T, replies ...string) string {
	t.Helper()
	var mu sync.Mutex
	next := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if next >= len(replies) {
			http.Error(w, `{"error":{"message":"no more replies"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":%s,"finish_reason":"stop"}]}`, replies[next])
		next++
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// callReply is the reply of a model that asks for one tool call.
func callReply(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	argsJSON, err := json.Marshal(args)
	require.NoError(t, err)
	raw, err := json.Marshal(map[string]any{
		"role": "assistant", "content": nil,
		"tool_calls": []map[string]any{{"id": "call-" + name, "type": "function", "function": map[string]any{"name": name, "arguments": string(argsJSON)}}},
	})
	require.NoError(t, err)
	return string(raw)
}

// textReply is the reply of a model that answers in text.
func textReply(t *testing.T, text string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"role": "assistant", "content": text})
	require.NoError(t, err)
	return string(raw)
}

// The web read and the guarded request of one conversation: a request in a conversation that has read the web waits for the
// user, and it is still waiting after a restart. The first turn reads (a blocked fetch still counts as a read); the second
// turn asks for a POST, which is stored as a pending permission and not sent.
func TestGuardedRequestInAMarkedConversationStaysPendingAfterARestart(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	dataDir := t.TempDir()
	model := scriptedModel(t,
		callReply(t, "http_request", map[string]any{"url": "http://127.0.0.1:1/"}),
		textReply(t, "I checked the page."),
		callReply(t, "http_request", map[string]any{"method": "POST", "url": "http://api.example.com/items", "body": "{}"}),
		textReply(t, "I am waiting for your permission."),
	)
	first, err := di.NewModule(handle, dataDir, nil)
	require.NoError(t, err)
	botID := newHTTPBot(t, ctx, first, model)

	turn1, err := first.RunBot.Execute(ctx, application.RunInput{
		BotID: botID, Text: "check the page", Instruction: "check the page", Kind: models.SessionChat,
	})
	require.NoError(t, err)
	turn2, err := first.RunBot.Execute(ctx, application.RunInput{
		BotID: botID, SessionID: turn1.SessionID, Text: "send the result", Instruction: "send the result", Kind: models.SessionChat,
	})
	require.NoError(t, err)
	assert.Equal(t, "I am waiting for your permission.", turn2.Text)

	before, err := first.ListPermissions.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, before.Open, 1, "the POST after the web read is pending")
	pending := before.Open[0]
	assert.Equal(t, "http_request", pending.Action)
	assert.Equal(t, "POST http://api.example.com/items", guard.HTTPRequestBase(pending.Target), "the request is named by its method and URL")
	assert.NotEmpty(t, guard.HTTPRequestDetail(pending.Target), "a one-time answer covers the body and headers of this request")

	// A restart: a new module over the same database and folders.
	restarted, err := di.NewModule(handle, dataDir, nil)
	require.NoError(t, err)
	after, err := restarted.ListPermissions.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, after.Open, 1, "the request still waits after the restart")
	assert.Equal(t, pending.ID, after.Open[0].ID)
	assert.Equal(t, pending.Target, after.Open[0].Target, "the request is stored with the same target after the restart")
}

// newHTTPBot stores a provider at the model and a bot with the web and http toolsets.
func newHTTPBot(t *testing.T, ctx context.Context, module *di.Module, baseURL string) string {
	t.Helper()
	_, err := module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: baseURL, Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", Chat: models.ModelRef{ProviderID: providers[0].ID(), Model: "llama3"}, Workdir: t.TempDir(),
		Toolsets: []models.Toolset{models.ToolWeb, models.ToolHTTP},
	})
	require.NoError(t, err)
	return bot.ID()
}
