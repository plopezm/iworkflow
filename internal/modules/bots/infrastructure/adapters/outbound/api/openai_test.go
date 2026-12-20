package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestOpenAIChatRequestShapeAndAuthHeader(t *testing.T) {
	var gotPath, gotAuth, gotContentType string
	var body map[string]any
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotContentType = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		require.Equal(t, http.MethodPost, r.Method)
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":7}}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialToken, server.URL+"/v1", testSecret)
	request := models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleSystem, Content: "Be brief."},
			{Role: models.RoleUser, Content: "hi"},
		},
		Tools:  []models.ToolDefinition{{Name: "echo", Description: "repeats", Schema: json.RawMessage(`{"type":"object"}`)}},
		Effort: models.EffortHigh,
	}

	resp, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "gpt-test").Complete(context.Background(), request)

	require.NoError(t, err)
	assert.Equal(t, "hello", resp.Text)
	assert.Equal(t, models.Usage{InputTokens: 11, OutputTokens: 7}, resp.Usage)
	assert.Equal(t, models.StopEnd, resp.Stop)
	assert.Equal(t, "/v1/chat/completions", gotPath)
	assert.Equal(t, "Bearer "+testSecret, gotAuth, "the credential goes in the header the provider says")
	assert.Equal(t, "application/json", gotContentType)
	assert.Equal(t, "gpt-test", body["model"])
	assert.Equal(t, "high", body["reasoning_effort"])
	messages := body["messages"].([]any)
	assert.Equal(t, map[string]any{"role": "system", "content": "Be brief."}, messages[0])
	assert.Equal(t, map[string]any{"role": "user", "content": "hi"}, messages[1])
	tools := body["tools"].([]any)
	require.Len(t, tools, 1)
	assert.Equal(t, "function", tools[0].(map[string]any)["type"])
	function := tools[0].(map[string]any)["function"].(map[string]any)
	assert.Equal(t, "echo", function["name"])
	assert.Equal(t, map[string]any{"type": "object"}, function["parameters"])
}

func TestOpenAIEffortIsSentOnlyWhenSet(t *testing.T) {
	cases := []struct {
		name   string
		effort models.Effort
		want   any
	}{
		{name: "low", effort: models.EffortLow, want: "low"},
		{name: "medium", effort: models.EffortMedium, want: "medium"},
		{name: "high", effort: models.EffortHigh, want: "high"},
		{name: "empty leaves the provider default", effort: "", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			server := serve(t, func(w http.ResponseWriter, r *http.Request) {
				body = decodeBody(t, r)
				writeJSON(w, http.StatusOK, openAIAnswer)
			})
			provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

			_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "m").Complete(context.Background(), models.ChatRequest{
				Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hi"}}, Effort: tc.effort,
			})

			require.NoError(t, err)
			assert.Equal(t, tc.want, body["reasoning_effort"])
			_, present := body["reasoning_effort"]
			assert.Equal(t, tc.effort != "", present)
			assert.NotContains(t, body, "tools", "no tools are sent when there are none")
		})
	}
}

func TestOpenAIParsesToolCalls(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[
			{"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"x\":1}"}}]},"finish_reason":"tool_calls"}],
			"usage":{"prompt_tokens":2,"completion_tokens":3}}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	resp, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.NoError(t, err)
	require.Len(t, resp.ToolCalls, 1)
	assert.Equal(t, "call_1", resp.ToolCalls[0].ID)
	assert.Equal(t, "echo", resp.ToolCalls[0].Name)
	assert.JSONEq(t, `{"x":1}`, string(resp.ToolCalls[0].Arguments))
	assert.Equal(t, models.StopToolUse, resp.Stop)
	assert.Empty(t, resp.Text)
}

func TestOpenAISendsToolCallsAndResultsBack(t *testing.T) {
	var body map[string]any
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, openAIAnswer)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "m").Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleUser, Content: "hi"},
			{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "call_1", Name: "echo", Arguments: json.RawMessage(`{"x":1}`)}}},
			{Role: models.RoleTool, ToolCallID: "call_1", ToolName: "echo", Content: "pong"},
		},
	})

	require.NoError(t, err)
	messages := body["messages"].([]any)
	require.Len(t, messages, 3)
	assistant := messages[1].(map[string]any)
	assert.Equal(t, "assistant", assistant["role"])
	assert.Nil(t, assistant["content"], "an assistant turn with only tool calls has null content")
	call := assistant["tool_calls"].([]any)[0].(map[string]any)
	assert.Equal(t, "call_1", call["id"])
	assert.Equal(t, "function", call["type"])
	function := call["function"].(map[string]any)
	assert.Equal(t, "echo", function["name"])
	assert.JSONEq(t, `{"x":1}`, function["arguments"].(string), "arguments go back as a JSON string")
	assert.Equal(t, map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "pong"}, messages[2])
}

func TestOpenAIRejectsToolArgumentsThatAreNotJSON(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"choices":[{"message":{"role":"assistant","tool_calls":[
			{"id":"c","type":"function","function":{"name":"echo","arguments":"{not json"}}]},"finish_reason":"tool_calls"}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.ErrorIs(t, err, berrors.ErrProviderResponse)
}

func TestOpenAILocalServerGetsNoAuthHeader(t *testing.T) {
	var gotAuth string
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		writeJSON(w, http.StatusOK, openAIAnswer)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")

	_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.NoError(t, err)
	assert.Empty(t, gotAuth)
}

func TestOpenAIEmbeddingsRequestShape(t *testing.T) {
	var gotPath, gotAuth string
	var body map[string]any
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, `{"data":[{"index":0,"embedding":[1,0]},{"index":1,"embedding":[0,1]}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	vectors, err := embedder(t, provider, "emb-1").Embed(context.Background(), []string{"alpha", "beta"})

	require.NoError(t, err)
	assert.Equal(t, "/v1/embeddings", gotPath)
	assert.Equal(t, "Bearer "+testSecret, gotAuth)
	assert.Equal(t, "emb-1", body["model"])
	assert.Equal(t, []any{"alpha", "beta"}, body["input"])
	assert.Equal(t, [][]float32{{1, 0}, {0, 1}}, vectors)
}

func TestOpenAIEmbeddingsKeepInputOrderByIndex(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"data":[
			{"index":2,"embedding":[0,0,1]},
			{"index":0,"embedding":[1,0,0]},
			{"index":1,"embedding":[0,1,0]}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	vectors, err := embedder(t, provider, "emb").Embed(context.Background(), []string{"a", "b", "c"})

	require.NoError(t, err)
	assert.Equal(t, [][]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, vectors, "the index field decides the order")
}

func TestOpenAIEmbeddingsRejectBrokenAnswers(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "fewer vectors than texts", body: `{"data":[{"index":0,"embedding":[1,0]}]}`},
		{name: "more vectors than texts", body: `{"data":[{"index":0,"embedding":[1,0]},{"index":1,"embedding":[0,1]},{"index":2,"embedding":[1,1]}]}`},
		{name: "index out of range", body: `{"data":[{"index":0,"embedding":[1,0]},{"index":5,"embedding":[0,1]}]}`},
		{name: "duplicate index", body: `{"data":[{"index":0,"embedding":[1,0]},{"index":0,"embedding":[0,1]}]}`},
		{name: "dimension mismatch", body: `{"data":[{"index":0,"embedding":[1,0]},{"index":1,"embedding":[0,1,0]}]}`},
		{name: "empty vector", body: `{"data":[{"index":0,"embedding":[]},{"index":1,"embedding":[]}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := serve(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, tc.body)
			})
			provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

			_, err := embedder(t, provider, "emb").Embed(context.Background(), []string{"a", "b"})

			require.ErrorIs(t, err, berrors.ErrEmbedding)
			assert.NotContains(t, err.Error(), testSecret)
		})
	}
}

func TestOpenAIEmbeddingsWithNoTextsMakesNoCall(t *testing.T) {
	var calls atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(w, http.StatusOK, `{"data":[]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	vectors, err := embedder(t, provider, "emb").Embed(context.Background(), nil)

	require.NoError(t, err)
	assert.Empty(t, vectors)
	assert.Equal(t, int32(0), calls.Load())
}
