package outbound

import (
	"context"
	"encoding/json"

	"iworkflow/internal/modules/bots/domain/models"
)

// ChatModel answers a conversation with one chat model. Streaming is not part of this port yet: a later adapter can
// add it as a separate optional interface (checked with a type assertion), so callers of Complete keep compiling.
type ChatModel interface {
	Complete(ctx context.Context, request models.ChatRequest) (models.ChatResponse, error)
}

// ChatModels gives the chat model of a model reference. The adapter resolves the provider of the model.
type ChatModels interface {
	For(ctx context.Context, model models.ModelRef) (ChatModel, error)
}

// Tool is an action a bot can take. Toolset says which bot setting enables it; Schema is the JSON Schema of its
// arguments. Execute returns the text the model reads back; a returned error is also shown to the model, not fatal.
type Tool interface {
	Name() string
	Description() string
	Toolset() models.Toolset
	Schema() json.RawMessage
	Execute(ctx context.Context, args json.RawMessage) (string, error)
}

// ExternalReader is an optional interface of a Tool whose calls read external content only for some arguments, such as the
// integrations tool, where reading an action is a read and writing one is not. A call that reads marks its conversation as
// having read the web, the same as the web tools, so the guarded requests of the conversation stay guarded.
type ExternalReader interface {
	// ReadsExternal reports whether a call with these arguments reads external content. It never runs the call.
	ReadsExternal(args json.RawMessage) bool
}

// ToolRegistry lists the tools a bot may call right now: only those of the toolsets the bot has enabled.
type ToolRegistry interface {
	For(ctx context.Context, bot models.Bot) []Tool
}
