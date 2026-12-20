package api

import (
	"context"
	"encoding/json"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// openAIChat talks to any OpenAI-compatible chat completions API (OpenAI, Ollama, LM Studio...).
type openAIChat struct {
	transport *Transport
	provider  models.Provider
	model     string
}

type openAIChatRequest struct {
	Model           string          `json:"model"`
	Messages        []openAIMessage `json:"messages"`
	Tools           []openAITool    `json:"tools,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
}

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    *string          `json:"content"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openAIToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function openAIFunctionCall `json:"function"`
}

type openAIFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openAITool struct {
	Type     string         `json:"type"`
	Function openAIFunction `json:"function"`
}

type openAIFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message      openAIResponseMessage `json:"message"`
		FinishReason string                `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type openAIResponseMessage struct {
	Content   *string          `json:"content"`
	ToolCalls []openAIToolCall `json:"tool_calls"`
}

// Complete sends the conversation and maps the answer. The effort is sent as reasoning_effort only when set.
func (c *openAIChat) Complete(ctx context.Context, request models.ChatRequest) (models.ChatResponse, error) {
	if err := validateEffort(request.Effort); err != nil {
		return models.ChatResponse{}, err
	}
	endpoint := c.provider.BaseURL() + "/chat/completions"
	body := openAIChatRequest{
		Model:           c.model,
		Messages:        openAIMessages(request.Messages),
		Tools:           openAITools(request.Tools),
		ReasoningEffort: string(request.Effort),
	}
	raw, err := c.transport.postJSON(ctx, c.provider, endpoint, nil, body)
	if err != nil {
		return models.ChatResponse{}, err
	}
	var answer openAIChatResponse
	if err := c.transport.decode(c.provider, endpoint, raw, &answer); err != nil {
		return models.ChatResponse{}, err
	}
	if len(answer.Choices) == 0 {
		return models.ChatResponse{}, fmt.Errorf("%w: the answer has no choice", berrors.ErrProviderResponse)
	}
	choice := answer.Choices[0]
	calls, err := toolCallsOf(choice.Message.ToolCalls)
	if err != nil {
		return models.ChatResponse{}, err
	}
	return models.ChatResponse{
		Text:      deref(choice.Message.Content),
		ToolCalls: calls,
		Usage:     models.Usage{InputTokens: answer.Usage.PromptTokens, OutputTokens: answer.Usage.CompletionTokens},
		Stop:      openAIStop(choice.FinishReason),
	}, nil
}

func openAIMessages(messages []models.ChatMessage) []openAIMessage {
	out := make([]openAIMessage, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case models.RoleAssistant:
			out = append(out, openAIMessage{Role: string(models.RoleAssistant), Content: nullableText(message.Content), ToolCalls: openAICalls(message.ToolCalls)})
		case models.RoleTool:
			content := message.Content
			out = append(out, openAIMessage{Role: string(models.RoleTool), Content: &content, ToolCallID: message.ToolCallID})
		default:
			content := message.Content
			out = append(out, openAIMessage{Role: string(message.Role), Content: &content})
		}
	}
	return out
}

func openAICalls(calls []models.ToolCall) []openAIToolCall {
	out := make([]openAIToolCall, 0, len(calls))
	for _, call := range calls {
		out = append(out, openAIToolCall{
			ID: call.ID, Type: "function",
			Function: openAIFunctionCall{Name: call.Name, Arguments: argumentsText(call.Arguments)},
		})
	}
	return out
}

func openAITools(tools []models.ToolDefinition) []openAITool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]openAITool, 0, len(tools))
	for _, tool := range tools {
		out = append(out, openAITool{
			Type:     "function",
			Function: openAIFunction{Name: tool.Name, Description: tool.Description, Parameters: schemaOrEmpty(tool.Schema)},
		})
	}
	return out
}

// toolCallsOf maps the calls of an answer. Arguments that are not JSON are refused, since they cannot be run.
func toolCallsOf(calls []openAIToolCall) ([]models.ToolCall, error) {
	out := make([]models.ToolCall, 0, len(calls))
	for _, call := range calls {
		if call.Function.Arguments != "" && !json.Valid([]byte(call.Function.Arguments)) {
			return nil, fmt.Errorf("%w: a tool call has arguments that are not JSON", berrors.ErrProviderResponse)
		}
		args := json.RawMessage(call.Function.Arguments)
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		out = append(out, models.ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: args})
	}
	return out, nil
}

func openAIStop(reason string) models.StopReason {
	switch reason {
	case "stop":
		return models.StopEnd
	case "tool_calls", "function_call":
		return models.StopToolUse
	case "length":
		return models.StopMaxTokens
	default:
		return models.StopOther
	}
}

// openAIEmbedder talks to the embeddings endpoint of an OpenAI-compatible API.
type openAIEmbedder struct {
	transport *Transport
	provider  models.Provider
	model     string
}

type openAIEmbeddingsRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type openAIEmbeddingsResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed returns one vector per text, in the order of the texts: the answer's index field decides the place of each
// vector. A short answer, a repeated or unknown index, an empty vector or vectors of different sizes are refused.
func (e *openAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	endpoint := e.provider.BaseURL() + "/embeddings"
	raw, err := e.transport.postJSON(ctx, e.provider, endpoint, nil, openAIEmbeddingsRequest{Model: e.model, Input: texts})
	if err != nil {
		return nil, err
	}
	var answer openAIEmbeddingsResponse
	if err := e.transport.decode(e.provider, endpoint, raw, &answer); err != nil {
		return nil, err
	}
	return orderVectors(answer, len(texts))
}

func orderVectors(answer openAIEmbeddingsResponse, count int) ([][]float32, error) {
	if len(answer.Data) != count {
		return nil, fmt.Errorf("%w: %d vectors for %d texts", berrors.ErrEmbedding, len(answer.Data), count)
	}
	out := make([][]float32, count)
	dimension := -1
	for _, item := range answer.Data {
		switch {
		case item.Index < 0 || item.Index >= count:
			return nil, fmt.Errorf("%w: index %d is out of range", berrors.ErrEmbedding, item.Index)
		case out[item.Index] != nil:
			return nil, fmt.Errorf("%w: index %d is repeated", berrors.ErrEmbedding, item.Index)
		case len(item.Embedding) == 0:
			return nil, fmt.Errorf("%w: a vector is empty", berrors.ErrEmbedding)
		case dimension == -1:
			dimension = len(item.Embedding)
		case len(item.Embedding) != dimension:
			return nil, fmt.Errorf("%w: the vectors do not share one dimension", berrors.ErrEmbedding)
		}
		out[item.Index] = item.Embedding
	}
	return out, nil
}

// validateEffort refuses an effort the adapters do not know; empty is the provider default.
func validateEffort(effort models.Effort) error {
	switch effort {
	case "", models.EffortLow, models.EffortMedium, models.EffortHigh:
		return nil
	default:
		return fmt.Errorf("%w: %q is not an effort", berrors.ErrInvalidBot, effort)
	}
}

// nullableText is null for an empty text, which the API accepts on turns that only call tools.
func nullableText(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// argumentsText is the JSON text of the arguments; empty arguments are an empty object.
func argumentsText(args json.RawMessage) string {
	if len(args) == 0 {
		return "{}"
	}
	return string(args)
}

// schemaOrEmpty returns the JSON Schema of a tool, or an empty object schema when there is none.
func schemaOrEmpty(schema json.RawMessage) json.RawMessage {
	if len(schema) == 0 {
		return json.RawMessage(`{"type":"object"}`)
	}
	return schema
}
