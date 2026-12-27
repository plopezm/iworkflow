// Package codex holds the runtime adapters of the Codex CLI. The terminal UI is in the terminal package; this package holds
// the chat side, which is not built yet.
//
//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package codex

import (
	"context"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// chatUnavailableMessage is what a codex task in chat is told: its chat (codex app-server) is a later phase.
const chatUnavailableMessage = "codex solo tiene modo terminal por ahora: el chat llegará en una fase posterior"

// ChatUnavailable is the chat adapter of codex until its app-server chat exists. The router needs a chat adapter for each
// runtime it registers; this one refuses every chat launch and command, starts nothing and declares no capability, so a
// codex task can only run in its terminal and the UI offers no chat action for it.
type ChatUnavailable struct{}

var _ outbound.AgentRuntime = (*ChatUnavailable)(nil)

// NewChatUnavailable returns the refusing chat adapter of codex.
func NewChatUnavailable() *ChatUnavailable {
	return &ChatUnavailable{}
}

// Start refuses the chat launch: nothing starts and no event is delivered.
func (*ChatUnavailable) Start(_ context.Context, _ models.TaskID, _ string, _ bool, _ models.LaunchOptions, _ inbound.AgentEventSink) error {
	return werrors.Unsupported(chatUnavailableMessage)
}

// Send refuses every command.
func (*ChatUnavailable) Send(_ context.Context, _ models.TaskID, _ models.AgentCommand) error {
	return werrors.Unsupported(chatUnavailableMessage)
}

// Stop has nothing to stop: no chat of codex runs.
func (*ChatUnavailable) Stop(_ context.Context, _ models.TaskID) error {
	return nil
}

// StopAll has nothing to stop.
func (*ChatUnavailable) StopAll(_ context.Context) {}

// IsRunning is always false: no chat of codex runs.
func (*ChatUnavailable) IsRunning(_ context.Context, _ models.TaskID) bool {
	return false
}

// Subagents is empty: the adapter runs no agent.
func (*ChatUnavailable) Subagents(_ context.Context, _ models.TaskID) []models.SubagentTask {
	return nil
}

// Capabilities declares nothing: the adapter cannot run any command.
func (*ChatUnavailable) Capabilities(_ models.TaskID) models.AgentCapabilities {
	return models.MinimalAgentCapabilities()
}

// RuntimeCapabilities declares nothing: the chat of codex is not offered.
func (*ChatUnavailable) RuntimeCapabilities(_ *models.RuntimeID) models.AgentCapabilities {
	return models.MinimalAgentCapabilities()
}
