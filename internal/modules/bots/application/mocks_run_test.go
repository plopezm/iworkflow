package application_test

import (
	"context"
	"encoding/json"
	"errors"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// chatStep is one scripted answer of the chat model.
type chatStep func(ctx context.Context) (models.ChatResponse, error)

// answer is a step that answers with text and no tool call.
func answer(text string) chatStep {
	return func(context.Context) (models.ChatResponse, error) {
		return models.ChatResponse{Text: text, Stop: models.StopEnd, Usage: models.Usage{InputTokens: 10, OutputTokens: 5}}, nil
	}
}

// askTool is a step that asks for one tool call.
func askTool(id string, name string, args string) chatStep {
	return func(context.Context) (models.ChatResponse, error) {
		return models.ChatResponse{
			ToolCalls: []models.ToolCall{{ID: id, Name: name, Arguments: json.RawMessage(args)}},
			Stop:      models.StopToolUse,
			Usage:     models.Usage{InputTokens: 3, OutputTokens: 2},
		}, nil
	}
}

// scriptedChat answers its steps in order and records every request. Once the steps run out it repeats fallback when
// it is set, and fails otherwise.
type scriptedChat struct {
	steps    []chatStep
	fallback chatStep
	requests []models.ChatRequest
}

func (c *scriptedChat) Complete(ctx context.Context, request models.ChatRequest) (models.ChatResponse, error) {
	c.requests = append(c.requests, request)
	step := c.fallback
	if len(c.steps) > 0 {
		step = c.steps[0]
		c.steps = c.steps[1:]
	}
	if step == nil {
		return models.ChatResponse{}, errors.New("no scripted answer left")
	}
	return step(ctx)
}

// scriptedChatModels hands out one scripted chat model for any model reference.
type scriptedChatModels struct {
	chat  *scriptedChat
	asked []models.ModelRef
}

func (f *scriptedChatModels) For(_ context.Context, model models.ModelRef) (outbound.ChatModel, error) {
	f.asked = append(f.asked, model)
	return f.chat, nil
}

// fakeTool records its calls and returns a fixed output or error.
type fakeTool struct {
	name    string
	toolset models.Toolset
	output  string
	err     error
	ran     []json.RawMessage
}

func (t *fakeTool) Name() string            { return t.name }
func (t *fakeTool) Description() string     { return "fake " + t.name }
func (t *fakeTool) Toolset() models.Toolset { return t.toolset }
func (t *fakeTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }

func (t *fakeTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	t.ran = append(t.ran, args)
	if t.err != nil {
		return "", t.err
	}
	return t.output, nil
}
