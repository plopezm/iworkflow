package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestAnthropicRequestShapeWithApiKeyHeader(t *testing.T) {
	var gotPath string
	var gotHeaders http.Header
	var body map[string]any
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotHeaders = r.URL.Path, r.Header.Clone()
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, anthropicAnswer)
	})
	provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, server.URL, testSecret)

	resp, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "claude-test").Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleSystem, Content: "Be brief."},
			{Role: models.RoleUser, Content: "hi"},
		},
		Tools: []models.ToolDefinition{{Name: "echo", Description: "repeats", Schema: json.RawMessage(`{"type":"object"}`)}},
	})

	require.NoError(t, err)
	assert.Equal(t, "ok", resp.Text)
	assert.Equal(t, models.StopEnd, resp.Stop)
	assert.Equal(t, models.Usage{InputTokens: 1, OutputTokens: 1}, resp.Usage)
	assert.Equal(t, "/v1/messages", gotPath)
	assert.Equal(t, testSecret, gotHeaders.Get("x-api-key"))
	assert.Empty(t, gotHeaders.Get("Authorization"), "an API key goes in x-api-key, not in a bearer header")
	assert.Equal(t, "2023-06-01", gotHeaders.Get("anthropic-version"))
	assert.Equal(t, "claude-test", body["model"])
	assert.Equal(t, "Be brief.", body["system"], "the system prompt is top-level, not a message")
	messages := body["messages"].([]any)
	require.Len(t, messages, 1)
	assert.Equal(t, map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "hi"}}}, messages[0])
	tools := body["tools"].([]any)
	require.Len(t, tools, 1)
	assert.Equal(t, "echo", tools[0].(map[string]any)["name"])
	assert.Equal(t, map[string]any{"type": "object"}, tools[0].(map[string]any)["input_schema"])
	assert.NotContains(t, body, "thinking", "no thinking block without an effort")
}

func TestAnthropicTokenUsesBearerHeader(t *testing.T) {
	var gotHeaders http.Header
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		writeJSON(w, http.StatusOK, anthropicAnswer)
	})
	provider := newProvider(t, models.KindAnthropic, models.CredentialToken, server.URL, testSecret)

	_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "claude-test").Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hi"}},
	})

	require.NoError(t, err)
	assert.Equal(t, "Bearer "+testSecret, gotHeaders.Get("Authorization"))
	assert.Empty(t, gotHeaders.Get("x-api-key"))
}

func TestAnthropicEffortMapsToThinkingBudget(t *testing.T) {
	cases := []struct {
		name       string
		effort     models.Effort
		maxOutput  int
		wantBudget int
		wantMax    int
	}{
		{name: "low", effort: models.EffortLow, maxOutput: 1000, wantBudget: 2048, wantMax: 3048},
		{name: "medium", effort: models.EffortMedium, maxOutput: 1000, wantBudget: 8192, wantMax: 9192},
		{name: "high", effort: models.EffortHigh, maxOutput: 1000, wantBudget: 16384, wantMax: 17384},
		{name: "empty sends no thinking block", effort: "", maxOutput: 1000, wantBudget: 0, wantMax: 1000},
		{name: "zero output uses the default answer size", effort: "", maxOutput: 0, wantBudget: 0, wantMax: 4096},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			server := serve(t, func(w http.ResponseWriter, r *http.Request) {
				body = decodeBody(t, r)
				writeJSON(w, http.StatusOK, anthropicAnswer)
			})
			provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, server.URL, testSecret)

			_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "claude-test").Complete(context.Background(), models.ChatRequest{
				Messages:        []models.ChatMessage{{Role: models.RoleUser, Content: "hi"}},
				Effort:          tc.effort,
				MaxOutputTokens: tc.maxOutput,
			})

			require.NoError(t, err)
			assert.Equal(t, float64(tc.wantMax), body["max_tokens"])
			if tc.wantBudget == 0 {
				assert.NotContains(t, body, "thinking")
				return
			}
			thinking := body["thinking"].(map[string]any)
			assert.Equal(t, "enabled", thinking["type"])
			assert.Equal(t, float64(tc.wantBudget), thinking["budget_tokens"])
			assert.Greater(t, body["max_tokens"].(float64), thinking["budget_tokens"].(float64), "max_tokens must exceed the budget")
		})
	}
}

func TestAnthropicParsesToolUse(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"content":[
			{"type":"text","text":"let me check"},
			{"type":"tool_use","id":"toolu_1","name":"echo","input":{"x":1}}],
			"stop_reason":"tool_use","usage":{"input_tokens":4,"output_tokens":9}}`)
	})
	provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, server.URL, testSecret)

	resp, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "claude-test").Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hi"}},
	})

	require.NoError(t, err)
	assert.Equal(t, "let me check", resp.Text)
	require.Len(t, resp.ToolCalls, 1)
	assert.Equal(t, "toolu_1", resp.ToolCalls[0].ID)
	assert.Equal(t, "echo", resp.ToolCalls[0].Name)
	assert.JSONEq(t, `{"x":1}`, string(resp.ToolCalls[0].Arguments))
	assert.Equal(t, models.StopToolUse, resp.Stop)
	assert.Equal(t, models.Usage{InputTokens: 4, OutputTokens: 9}, resp.Usage)
}

func TestAnthropicMapsToolCallsAndResultsAsContentBlocks(t *testing.T) {
	var body map[string]any
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, anthropicAnswer)
	})
	provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, server.URL, testSecret)

	_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "claude-test").Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleSystem, Content: "rules"},
			{Role: models.RoleUser, Content: "hi"},
			{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{
				{ID: "toolu_1", Name: "echo", Arguments: json.RawMessage(`{"x":1}`)},
				{ID: "toolu_2", Name: "echo", Arguments: json.RawMessage(`{"x":2}`)},
			}},
			{Role: models.RoleTool, ToolCallID: "toolu_1", ToolName: "echo", Content: "one"},
			{Role: models.RoleTool, ToolCallID: "toolu_2", ToolName: "echo", Content: "two"},
		},
	})

	require.NoError(t, err)
	assert.Equal(t, "rules", body["system"])
	messages := body["messages"].([]any)
	require.Len(t, messages, 3, "the two tool results are one user turn")
	assistant := messages[1].(map[string]any)
	assert.Equal(t, "assistant", assistant["role"])
	blocks := assistant["content"].([]any)
	require.Len(t, blocks, 2)
	first := blocks[0].(map[string]any)
	assert.Equal(t, "tool_use", first["type"])
	assert.Equal(t, "toolu_1", first["id"])
	assert.Equal(t, "echo", first["name"])
	assert.Equal(t, map[string]any{"x": float64(1)}, first["input"])
	results := messages[2].(map[string]any)
	assert.Equal(t, "user", results["role"])
	resultBlocks := results["content"].([]any)
	require.Len(t, resultBlocks, 2)
	assert.Equal(t, map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": "one"}, resultBlocks[0])
	assert.Equal(t, map[string]any{"type": "tool_result", "tool_use_id": "toolu_2", "content": "two"}, resultBlocks[1])
}

func TestAnthropicReturnsThinkingBlocksAndSendsThemBack(t *testing.T) {
	var secondBody map[string]any
	calls := 0
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			writeJSON(w, http.StatusOK, `{"content":[
				{"type":"thinking","thinking":"hmm","signature":"sig-1"},
				{"type":"tool_use","id":"toolu_1","name":"echo","input":{}}],
				"stop_reason":"tool_use","usage":{"input_tokens":1,"output_tokens":1}}`)
			return
		}
		secondBody = decodeBody(t, r)
		writeJSON(w, http.StatusOK, anthropicAnswer)
	})
	provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, server.URL, testSecret)
	model := chatModel(t, provider, (&recordingSleeper{}).Sleep, "claude-test")

	first, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hi"}}, Effort: models.EffortLow,
	})
	require.NoError(t, err)
	require.NotEmpty(t, first.Opaque, "the thinking blocks are kept with the turn")

	_, err = model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleUser, Content: "hi"},
			{Role: models.RoleAssistant, ToolCalls: first.ToolCalls, Opaque: first.Opaque},
			{Role: models.RoleTool, ToolCallID: "toolu_1", ToolName: "echo", Content: "pong"},
		},
		Effort: models.EffortLow,
	})

	require.NoError(t, err)
	assistant := secondBody["messages"].([]any)[1].(map[string]any)
	blocks := assistant["content"].([]any)
	assert.Equal(t, map[string]any{"type": "thinking", "thinking": "hmm", "signature": "sig-1"}, blocks[0],
		"the thinking block goes back first, verbatim, with its signature")
}

func TestAnthropicDoesNotServeEmbeddings(t *testing.T) {
	provider := newProvider(t, models.KindAnthropic, models.CredentialAPIKey, "https://api.anthropic.com", testSecret)
	embedders := api.NewEmbedders(fakeProviders{provider.ID(): provider}, api.NewTransport(nil, nil))

	_, err := embedders.For(context.Background(), models.ModelRef{ProviderID: "p", Model: "emb"})

	require.ErrorIs(t, err, berrors.ErrEmbeddingsUnsupported)
}
