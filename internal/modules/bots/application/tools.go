package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ToolProviderFunc returns the tools a bot could use, built for that bot. The registry keeps only the ones whose
// toolset the bot has enabled, so a provider can list all of its tools.
type ToolProviderFunc func(bot models.Bot) []outbound.Tool

// ToolRegistry composes tool providers. A new toolset plugs in as one more provider, without changing RunBot.
type ToolRegistry struct{ providers []ToolProviderFunc }

// NewToolRegistry builds a registry over the providers.
func NewToolRegistry(providers ...ToolProviderFunc) *ToolRegistry {
	return &ToolRegistry{providers: providers}
}

// For returns the tools of the toolsets the bot has enabled, in provider order.
func (r *ToolRegistry) For(_ context.Context, bot models.Bot) []outbound.Tool {
	var tools []outbound.Tool
	for _, provider := range r.providers {
		for _, tool := range provider(bot) {
			if bot.Has(tool.Toolset()) {
				tools = append(tools, tool)
			}
		}
	}
	return tools
}

// funcTool is a tool made of its metadata and a function.
type funcTool struct {
	name        string
	description string
	toolset     models.Toolset
	schema      json.RawMessage
	run         func(ctx context.Context, args json.RawMessage) (string, error)
}

func (t *funcTool) Name() string            { return t.name }
func (t *funcTool) Description() string     { return t.description }
func (t *funcTool) Toolset() models.Toolset { return t.toolset }
func (t *funcTool) Schema() json.RawMessage { return t.schema }

func (t *funcTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return t.run(ctx, args)
}

const (
	memorySaveSchema    = `{"type":"object","properties":{"content":{"type":"string","description":"The fact to remember, in plain text."}},"required":["content"]}`
	memorySearchSchema  = `{"type":"object","properties":{"query":{"type":"string","description":"What to look for."},"top_k":{"type":"integer","minimum":1,"maximum":50}},"required":["query"]}`
	sessionSearchSchema = `{"type":"object","properties":{"query":{"type":"string","description":"Words to find in past conversations and runs."},"limit":{"type":"integer","minimum":1,"maximum":50}},"required":["query"]}`
)

// NewMemoryTools offers memory_save and memory_search, which use the bot's own memory file.
func NewMemoryTools(deps MemoryDeps) ToolProviderFunc {
	save := NewSaveMemory(deps)
	search := NewSearchMemory(deps)
	return func(bot models.Bot) []outbound.Tool {
		id := bot.ID()
		return []outbound.Tool{
			&funcTool{
				name:        "memory_save",
				description: "Save a fact to remember in later conversations.",
				toolset:     models.ToolMemory,
				schema:      json.RawMessage(memorySaveSchema),
				run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var in struct {
						Content string `json:"content"`
					}
					if err := decodeArgs(args, &in); err != nil {
						return "", err
					}
					write, err := save.Execute(ctx, id, in.Content)
					if err != nil {
						return "", err
					}
					if write.Embedded {
						return fmt.Sprintf("saved memory %s (%d chunks, indexed for semantic search)", write.Memory.ID(), write.Chunks), nil
					}
					return fmt.Sprintf("saved memory %s (%d chunks, keyword search only)", write.Memory.ID(), write.Chunks), nil
				},
			},
			&funcTool{
				name:        "memory_search",
				description: "Search the memories saved for this bot and return the best matches.",
				toolset:     models.ToolMemory,
				schema:      json.RawMessage(memorySearchSchema),
				run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var in struct {
						Query string `json:"query"`
						TopK  int    `json:"top_k"`
					}
					if err := decodeArgs(args, &in); err != nil {
						return "", err
					}
					found, err := search.Execute(ctx, id, in.Query, in.TopK)
					if err != nil {
						return "", err
					}
					if len(found.Hits) == 0 {
						return "no matching memories", nil
					}
					var b strings.Builder
					fmt.Fprintf(&b, "mode: %s\n", found.Mode)
					for _, hit := range found.Hits {
						fmt.Fprintf(&b, "- [%s#%d] %s\n", hit.MemoryID, hit.Index, hit.Text)
					}
					return strings.TrimRight(b.String(), "\n"), nil
				},
			},
		}
	}
}

// NewSessionTools offers session_search, which searches past chats and scheduled runs.
func NewSessionTools(deps MemoryDeps) ToolProviderFunc {
	search := NewSearchSessions(deps)
	return func(bot models.Bot) []outbound.Tool {
		id := bot.ID()
		return []outbound.Tool{
			&funcTool{
				name:        "session_search",
				description: "Search past conversations and scheduled runs of this bot.",
				toolset:     models.ToolSessionSearch,
				schema:      json.RawMessage(sessionSearchSchema),
				run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var in struct {
						Query string `json:"query"`
						Limit int    `json:"limit"`
					}
					if err := decodeArgs(args, &in); err != nil {
						return "", err
					}
					hits, err := search.Execute(ctx, id, in.Query, in.Limit)
					if err != nil {
						return "", err
					}
					if len(hits) == 0 {
						return "no matching messages", nil
					}
					var b strings.Builder
					for _, hit := range hits {
						fmt.Fprintf(&b, "- [%s %s %s] %s\n", hit.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), hit.Kind, hit.Role, hit.Content)
					}
					return strings.TrimRight(b.String(), "\n"), nil
				},
			},
		}
	}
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
