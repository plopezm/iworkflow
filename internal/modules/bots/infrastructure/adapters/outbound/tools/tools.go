// Package tools is the outbound adapter that gives a bot its file and shell tools. It reaches the disk and the processes
// only through the guard (internal/core/guard): every path is authorized before it is opened, and every command runs
// through the guard's executor. Application and domain never import this package.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Names of the tools offered to the model.
const (
	nameRead  string = "read"
	nameWrite string = "write"
	nameEdit  string = "edit"
	nameBash  string = "bash"
)

// Limits of the file and shell tools.
const (
	// maxFileBytes caps content written by write and edit, and the size of a file edit reads.
	maxFileBytes int = 1 << 20
	// maxReadLines caps the lines one read returns.
	maxReadLines int = 2000
	// maxReadBytes caps the bytes one read returns, numbers included.
	maxReadBytes int = 64 << 10
	// maxLineBytes caps one line of a read, so a single long line cannot exceed the byte cap on its own.
	maxLineBytes int = maxReadBytes / 2
	// binarySniffBytes is how much of a file is checked for NUL bytes before it is treated as text.
	binarySniffBytes int = 8 << 10
	// maxBashTimeoutSeconds is the longest timeout bash accepts, the guard's own limit.
	maxBashTimeoutSeconds int = int(guard.MaxTimeout / time.Second)
	// defaultFileMode is the mode of a file the tools create.
	defaultFileMode = 0o644
)

// botTool is one tool: its metadata and the function that runs it.
type botTool struct {
	name        string
	description string
	toolset     models.Toolset
	schema      json.RawMessage
	run         func(ctx context.Context, args json.RawMessage) (string, error)
}

// Name returns the name the model calls the tool by.
func (t *botTool) Name() string { return t.name }

// Description says what the tool does, for the model.
func (t *botTool) Description() string { return t.description }

// Toolset is the bot setting that enables the tool.
func (t *botTool) Toolset() models.Toolset { return t.toolset }

// Schema is the JSON Schema of the arguments.
func (t *botTool) Schema() json.RawMessage { return t.schema }

// Execute runs the tool. A returned error is shown to the model.
func (t *botTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return t.run(ctx, args)
}

// NewBotTools builds the tools of the bots: read, write and edit (toolset fs) and bash (toolset bash). The provider
// builds them for one bot, whose id is the actor the guard checks. The registry keeps only the tools whose toolset
// the bot has enabled.
func NewBotTools(g *guard.Guard, executor *guard.Executor, roots guard.RootLookup) (application.ToolProviderFunc, error) {
	if g == nil || executor == nil || roots == nil {
		return nil, fmt.Errorf("%w: bot tools need a guard, an executor and a root lookup", guard.ErrInvalidConfig)
	}
	edits := &pathLocks{}
	return func(bot models.Bot) []outbound.Tool {
		access := fileAccess{actor: bot.ID(), guard: g, roots: roots, edits: edits}
		return []outbound.Tool{
			newReadTool(access),
			newWriteTool(access),
			newEditTool(access),
			newBashTool(bot.ID(), executor, roots),
		}
	}, nil
}

// decodeArgs reads the JSON arguments the model sent. Empty arguments are an empty object.
func decodeArgs(args json.RawMessage, into any) error {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if err := json.Unmarshal(args, into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}
