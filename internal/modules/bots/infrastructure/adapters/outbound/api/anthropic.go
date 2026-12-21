package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

const (
	anthropicVersion = "2023-06-01"
	// defaultAnswerTokens is the answer size when the request gives none.
	defaultAnswerTokens = 4096
)

// thinkingBudgets maps an effort to the thinking budget of Anthropic's extended thinking.
var thinkingBudgets = map[models.Effort]int{
	models.EffortLow:    2048,
	models.EffortMedium: 8192,
	models.EffortHigh:   16384,
}

// anthropicChat talks to the native Anthropic Messages API.
type anthropicChat struct {
	transport *Transport
	provider  models.Provider
	model     string
}

type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system,omitempty"`
	Messages  []anthropicMessage `json:"messages"`
	Tools     []anthropicTool    `json:"tools,omitempty"`
	Thinking  *anthropicThinking `json:"thinking,omitempty"`
}

type anthropicThinking struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type anthropicText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type anthropicToolUse struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type anthropicToolResult struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicResponse struct {
	Content    []json.RawMessage `json:"content"`
	StopReason string            `json:"stop_reason"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// Complete sends the conversation. The system prompts go top-level, tool results go back as tool_result blocks, and
// the effort becomes a thinking budget. Without an effort no thinking block is sent.
func (c *anthropicChat) Complete(ctx context.Context, request models.ChatRequest) (models.ChatResponse, error) {
	if c.provider.Retired() {
		return models.ChatResponse{}, retiredProviderError(c.provider)
	}
	budget := 0
	if request.Effort != "" {
		value, ok := thinkingBudgets[request.Effort]
		if !ok {
			return models.ChatResponse{}, fmt.Errorf("%w: %q is not an effort", berrors.ErrInvalidBot, request.Effort)
		}
		budget = value
	}
	answerTokens := request.MaxOutputTokens
	if answerTokens <= 0 {
		answerTokens = defaultAnswerTokens
	}
	system, messages, err := anthropicConversation(request.Messages)
	if err != nil {
		return models.ChatResponse{}, err
	}
	body := anthropicRequest{
		Model:     c.model,
		MaxTokens: answerTokens + budget, // max_tokens must exceed the thinking budget, so the answer is added to it
		System:    system,
		Messages:  messages,
		Tools:     anthropicTools(request.Tools),
	}
	if budget > 0 {
		body.Thinking = &anthropicThinking{Type: "enabled", BudgetTokens: budget}
	}
	endpoint := c.provider.BaseURL() + "/v1/messages"
	headers := map[string]string{"anthropic-version": anthropicVersion}
	raw, err := c.transport.postJSON(ctx, c.provider, endpoint, headers, body)
	if err != nil {
		return models.ChatResponse{}, err
	}
	var answer anthropicResponse
	if err := c.transport.decode(c.provider, endpoint, raw, &answer); err != nil {
		return models.ChatResponse{}, err
	}
	return anthropicAnswer(answer)
}

// anthropicConversation maps the neutral turns. Several system turns become one system prompt. Consecutive tool
// results share one user turn, as the API requires.
func anthropicConversation(turns []models.ChatMessage) (string, []anthropicMessage, error) {
	var system []string
	var out []anthropicMessage
	inToolResults := false
	for _, turn := range turns {
		if turn.Role == models.RoleTool {
			block := anthropicToolResult{Type: "tool_result", ToolUseID: turn.ToolCallID, Content: turn.Content}
			if inToolResults {
				last := &out[len(out)-1]
				last.Content = append(last.Content, block)
			} else {
				out = append(out, anthropicMessage{Role: "user", Content: []any{block}})
			}
			inToolResults = true
			continue
		}
		inToolResults = false
		switch turn.Role {
		case models.RoleSystem:
			system = append(system, turn.Content)
		case models.RoleUser:
			out = append(out, anthropicMessage{Role: "user", Content: []any{anthropicText{Type: "text", Text: turn.Content}}})
		case models.RoleAssistant:
			blocks, err := assistantBlocks(turn)
			if err != nil {
				return "", nil, err
			}
			if len(blocks) > 0 {
				out = append(out, anthropicMessage{Role: "assistant", Content: blocks})
			}
		}
	}
	return strings.Join(system, "\n\n"), out, nil
}

// assistantBlocks puts back what the model said: its provider state first (thinking blocks), then its text and its
// tool calls.
func assistantBlocks(turn models.ChatMessage) ([]any, error) {
	var blocks []any
	if len(turn.Opaque) > 0 {
		var kept []json.RawMessage
		if err := json.Unmarshal(turn.Opaque, &kept); err != nil {
			return nil, fmt.Errorf("assistant turn has invalid provider state: %w", err)
		}
		for _, block := range kept {
			blocks = append(blocks, block)
		}
	}
	if turn.Content != "" {
		blocks = append(blocks, anthropicText{Type: "text", Text: turn.Content})
	}
	for _, call := range turn.ToolCalls {
		input := call.Arguments
		if len(input) == 0 {
			input = json.RawMessage("{}")
		}
		blocks = append(blocks, anthropicToolUse{Type: "tool_use", ID: call.ID, Name: call.Name, Input: input})
	}
	return blocks, nil
}

func anthropicTools(tools []models.ToolDefinition) []anthropicTool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]anthropicTool, 0, len(tools))
	for _, tool := range tools {
		out = append(out, anthropicTool{Name: tool.Name, Description: tool.Description, InputSchema: schemaOrEmpty(tool.Schema)})
	}
	return out
}

// anthropicAnswer maps the content blocks. Thinking blocks are kept verbatim in Opaque, because the API wants them
// back, with their signatures, on the turn that follows a tool call.
func anthropicAnswer(answer anthropicResponse) (models.ChatResponse, error) {
	var text strings.Builder
	var calls []models.ToolCall
	var thinking []json.RawMessage
	for _, raw := range answer.Content {
		var block struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(raw, &block); err != nil {
			return models.ChatResponse{}, fmt.Errorf("%w: a content block is not JSON", berrors.ErrProviderResponse)
		}
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			args := block.Input
			if len(args) == 0 {
				args = json.RawMessage("{}")
			}
			calls = append(calls, models.ToolCall{ID: block.ID, Name: block.Name, Arguments: args})
		case "thinking", "redacted_thinking":
			thinking = append(thinking, raw)
		}
	}
	response := models.ChatResponse{
		Text:      text.String(),
		ToolCalls: calls,
		Usage:     models.Usage{InputTokens: answer.Usage.InputTokens, OutputTokens: answer.Usage.OutputTokens},
		Stop:      anthropicStop(answer.StopReason),
	}
	if len(thinking) > 0 {
		opaque, err := json.Marshal(thinking)
		if err != nil {
			return models.ChatResponse{}, fmt.Errorf("%w: keep thinking blocks: %w", berrors.ErrProviderResponse, err)
		}
		response.Opaque = opaque
	}
	return response, nil
}

func anthropicStop(reason string) models.StopReason {
	switch reason {
	case "end_turn", "stop_sequence":
		return models.StopEnd
	case "tool_use":
		return models.StopToolUse
	case "max_tokens":
		return models.StopMaxTokens
	default:
		return models.StopOther
	}
}
