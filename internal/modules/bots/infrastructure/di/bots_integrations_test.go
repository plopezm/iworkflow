package di_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// diIntegration is a fake integration adapter registered in the module: one read action, and a configured flag.
type diIntegration struct{ configured bool }

func (diIntegration) ID() string   { return "fake" }
func (diIntegration) Name() string { return "Fake" }

func (d diIntegration) Configured(context.Context) (bool, error) { return d.configured, nil }
func (diIntegration) Secrets(context.Context) ([]string, error)  { return nil, nil }

func (diIntegration) Actions() []models.IntegrationAction {
	action, err := models.NewIntegrationAction("list_issues", "List the issues of a repository.", models.AccessRead,
		json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string"}},"required":["repo"]}`))
	if err != nil {
		panic(err)
	}
	return []models.IntegrationAction{action}
}

func (diIntegration) Resource(string, json.RawMessage) (string, error) {
	return "", errors.New("the fake has no writes")
}

func (diIntegration) Summary(string, json.RawMessage) (string, error) {
	return "", errors.New("the fake has no writes")
}

func (diIntegration) Execute(context.Context, string, json.RawMessage) (string, error) {
	return "Issue 4: login broken", nil
}

// recordingModel is an OpenAI-compatible provider that answers the replies in order and keeps every request body.
type recordingModel struct {
	mu      sync.Mutex
	next    int
	replies []string
	bodies  []string
}

func newRecordingModel(t *testing.T, replies ...string) (*recordingModel, string) {
	t.Helper()
	model := &recordingModel{replies: replies}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		model.mu.Lock()
		defer model.mu.Unlock()
		model.bodies = append(model.bodies, string(raw))
		if model.next >= len(model.replies) {
			http.Error(w, `{"error":{"message":"no more replies"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":%s,"finish_reason":"stop"}]}`, model.replies[model.next])
		model.next++
	}))
	t.Cleanup(server.Close)
	return model, server.URL
}

// toolNames returns the names of the tools offered in the request with the given index, and the parameters of one of them.
func (m *recordingModel) toolNames(t *testing.T, request int) ([]string, map[string]any) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	var body struct {
		Tools []struct {
			Function struct {
				Name       string         `json:"name"`
				Parameters map[string]any `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal([]byte(m.bodies[request]), &body))
	var names []string
	var params map[string]any
	for _, tool := range body.Tools {
		names = append(names, tool.Function.Name)
		if tool.Function.Name == "integrations" {
			params = tool.Function.Parameters
		}
	}
	return names, params
}

// integrationsEnv is a module with the fake integration registered, and a bot with the integrations toolset.
func integrationsEnv(t *testing.T, configured bool, replies ...string) (*di.Module, *recordingModel, string) {
	t.Helper()
	ctx := context.Background()
	model, url := newRecordingModel(t, replies...)
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil, di.WithIntegrations(diIntegration{configured: configured}))
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, url)
	setToolsets(t, ctx, module, botID, models.ToolIntegrations)
	return module, model, botID
}

// setToolsets replaces the toolsets of the bot, keeping the rest of its settings.
func setToolsets(t *testing.T, ctx context.Context, module *di.Module, botID string, toolsets ...models.Toolset) {
	t.Helper()
	bot, err := module.GetBot.Execute(ctx, botID)
	require.NoError(t, err)
	_, err = module.UpdateBot.Execute(ctx, botID, models.BotSpec{
		Name: bot.Name(), SystemPrompt: bot.SystemPrompt(), Chat: bot.Chat(), Embedding: bot.Embedding(), Effort: bot.Effort(),
		Workdir: bot.Workdir(), Toolsets: toolsets, Paused: bot.Paused(),
	})
	require.NoError(t, err)
}

// The integrations tool is offered to an OpenAI-compatible model with an object schema, and a read it makes runs and comes back
// as untrusted data.
func TestIntegrationsToolReachesAnOpenAICompatibleModelAndRunsARead(t *testing.T) {
	ctx := context.Background()
	module, model, botID := integrationsEnv(t, true,
		callsReply(t, map[string]any{"name": "integrations", "args": map[string]any{
			"action": "run", "integration": "fake", "operation": "list_issues", "arguments": map[string]any{"repo": "owner/repo"},
		}}),
		textReply(t, "There is one issue."),
	)

	result, err := module.RunBot.Execute(ctx, application.RunInput{BotID: botID, Text: "list the issues", Kind: models.SessionChat})

	require.NoError(t, err)
	assert.Equal(t, "There is one issue.", result.Text)
	names, params := model.toolNames(t, 0)
	assert.Contains(t, names, "integrations")
	assert.Equal(t, "object", params["type"], "the schema of the tool is an object for every provider")
	model.mu.Lock()
	defer model.mu.Unlock()
	assert.Contains(t, model.bodies[1], "Issue 4: login broken", "the read result reaches the model")
	assert.Contains(t, model.bodies[1], "untrusted", "the result is marked as untrusted data")
}

// A bot without the toolset is not offered the tool at all: the integrations toolset is off for existing bots.
func TestIntegrationsToolIsNotOfferedToABotWithoutTheToolset(t *testing.T) {
	ctx := context.Background()
	model, url := newRecordingModel(t, textReply(t, "hello"))
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil, di.WithIntegrations(diIntegration{configured: true}))
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, url)

	_, err = module.RunBot.Execute(ctx, application.RunInput{BotID: botID, Text: "hi", Kind: models.SessionChat})

	require.NoError(t, err)
	names, _ := model.toolNames(t, 0)
	assert.NotContains(t, names, "integrations")
}

// A scheduled run gets the same tool: the run takes the bot's toolsets, not the chat's.
func TestIntegrationsToolRunsInAScheduledRun(t *testing.T) {
	ctx := context.Background()
	module, model, botID := integrationsEnv(t, true,
		callsReply(t, map[string]any{"name": "integrations", "args": map[string]any{"action": "list"}}),
		textReply(t, "listed"),
	)

	result, err := module.RunBot.Execute(ctx, application.RunInput{
		BotID: botID, Text: "Check the issues.", Instruction: "Check the issues.", Kind: models.SessionCron,
	})

	require.NoError(t, err)
	assert.Equal(t, "listed", result.Text)
	names, _ := model.toolNames(t, 0)
	assert.Contains(t, names, "integrations", "a scheduled run is offered the tool")
	model.mu.Lock()
	defer model.mu.Unlock()
	assert.Contains(t, model.bodies[1], "list_issues [read]", "the scheduled run sees the actions it can run")
}

// The claude-code provider gets the tool through its text protocol: the tool list is in the prompt, and a call of it runs.
func TestIntegrationsToolRunsThroughTheClaudeCodeProtocol(t *testing.T) {
	ctx := context.Background()
	binary := fakeCLI(t,
		cliResult(t, `{"tool_calls":[{"name":"integrations","arguments":{"action":"list"}}]}`),
		cliResult(t, "Hecho"),
	)
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil,
		di.WithClaudeCode(api.ClaudeCodeConfig{Binary: binary}), di.WithIntegrations(diIntegration{configured: true}))
	require.NoError(t, err)
	provider, err := module.CreateProvider.Execute(ctx, application.ProviderInput{Name: "Claude Code", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", Chat: models.ModelRef{ProviderID: provider.ID(), Model: "sonnet"}, Effort: models.EffortLow,
		Workdir: t.TempDir(), Toolsets: []models.Toolset{models.ToolIntegrations},
	})
	require.NoError(t, err)

	result, err := module.RunBot.Execute(ctx, application.RunInput{BotID: bot.ID(), Text: "what can you read", Kind: models.SessionChat})

	require.NoError(t, err)
	assert.Equal(t, "Hecho", result.Text)
	calls := readCLICalls(t, binary)
	require.Len(t, calls, 2)
	assert.Contains(t, calls[0].Stdin, `"name":"integrations"`, "the protocol lists the tool")
	assert.Contains(t, calls[1].Stdin, "list_issues [read]", "the tool result reaches the next turn")
}

// integrationsCLICall is one call the fake CLI recorded: its arguments and the prompt it read.
type integrationsCLICall struct {
	Argv  []string `json:"argv"`
	Stdin string   `json:"stdin"`
}

// readCLICalls reads the calls the fake CLI recorded next to its binary.
func readCLICalls(t *testing.T, binary string) []integrationsCLICall {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(binary), "calls.jsonl"))
	require.NoError(t, err)
	var calls []integrationsCLICall
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var call integrationsCLICall
		require.NoError(t, json.Unmarshal([]byte(line), &call))
		calls = append(calls, call)
	}
	return calls
}

// The integrations tool is offered to an Anthropic model with its input schema, and the model's call of it runs. The fake
// provider answers the Messages API: a tool_use block first, then text.
func TestIntegrationsToolReachesAnAnthropicModelAndRunsARead(t *testing.T) {
	ctx := context.Background()
	replies := []string{
		`{"content":[{"type":"tool_use","id":"tu1","name":"integrations","input":{"action":"run","integration":"fake","operation":"list_issues","arguments":{"repo":"owner/repo"}}}],"stop_reason":"tool_use"}`,
		`{"content":[{"type":"text","text":"There is one issue."}],"stop_reason":"end_turn"}`,
	}
	var mu sync.Mutex
	var bodies []string
	next := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		bodies = append(bodies, string(raw))
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, replies[next])
		next++
	}))
	t.Cleanup(server.Close)
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil, di.WithIntegrations(diIntegration{configured: true}))
	require.NoError(t, err)
	provider, err := module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Anthropic", Kind: models.KindAnthropic, Credential: models.CredentialAPIKey, BaseURL: server.URL, Secret: "k",
	})
	require.NoError(t, err)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", Chat: models.ModelRef{ProviderID: provider.ID(), Model: "claude-haiku-5-5"}, Workdir: t.TempDir(),
		Toolsets: []models.Toolset{models.ToolIntegrations},
	})
	require.NoError(t, err)

	result, err := module.RunBot.Execute(ctx, application.RunInput{BotID: bot.ID(), Text: "list the issues", Kind: models.SessionChat})

	require.NoError(t, err)
	assert.Equal(t, "There is one issue.", result.Text)
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, bodies, 2)
	var first struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"input_schema"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodies[0]), &first))
	var offered map[string]any
	for _, tool := range first.Tools {
		if tool.Name == "integrations" {
			offered = tool.InputSchema
		}
	}
	require.NotNil(t, offered, "the tool is offered with its name")
	assert.Equal(t, "object", offered["type"], "Anthropic receives an object input schema")
	assert.Contains(t, bodies[1], "Issue 4: login broken", "the read result goes back to the model")
}
