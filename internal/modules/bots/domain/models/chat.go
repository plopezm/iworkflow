package models

import "encoding/json"

// ChatMessage is one turn of a conversation, in a provider-neutral shape. Assistant turns carry the tool calls the
// model asked for; tool turns carry the output of one call, identified by ToolCallID.
type ChatMessage struct {
	Role       Role
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	ToolName   string
	// Opaque is provider state that came with an assistant turn and must go back verbatim with it (Anthropic's thinking
	// blocks, which carry signatures). Adapters that do not need it ignore it.
	Opaque json.RawMessage
}

// ToolCall is a tool the model asked to run. Arguments is the JSON object the model produced.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// ToolDefinition describes a tool the model may call. Schema is a JSON Schema object for its arguments.
type ToolDefinition struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

// ChatRequest is one call to a chat model. Effort is optional; MaxOutputTokens caps the answer, not the reasoning, and
// zero means the adapter default.
type ChatRequest struct {
	Messages        []ChatMessage
	Tools           []ToolDefinition
	Effort          Effort
	MaxOutputTokens int
}

// StopReason says why the model stopped.
type StopReason string

const (
	// StopEnd means the model finished its answer.
	StopEnd StopReason = "end"
	// StopToolUse means the model stopped to call tools.
	StopToolUse StopReason = "tool_use"
	// StopMaxTokens means the answer hit its limit.
	StopMaxTokens StopReason = "max_tokens"
	// StopOther is any other reason the provider reports.
	StopOther StopReason = "other"
)

// Usage counts the tokens of one or more calls.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// Add returns the sum of two usages.
func (u Usage) Add(other Usage) Usage {
	return Usage{InputTokens: u.InputTokens + other.InputTokens, OutputTokens: u.OutputTokens + other.OutputTokens}
}

// ChatResponse is what the model answered: text, tool calls, usage and the opaque state to send back with the turn.
type ChatResponse struct {
	Text      string
	ToolCalls []ToolCall
	Usage     Usage
	Stop      StopReason
	Opaque    json.RawMessage
}
