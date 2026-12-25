package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	memoryToolSchema   = `{"type":"object","properties":{"action":{"type":"string","enum":["add","replace","remove"],"description":"add stores a new memory; replace changes the memory with the given id; remove deletes it."},"id":{"type":"string","description":"The memory id, as returned by add or memory_search (replace, remove)."},"content":{"type":"string","description":"The fact to remember, in plain text (add, replace)."}},"required":["action"]}`
	memorySearchSchema = `{"type":"object","properties":{"query":{"type":"string","description":"What to look for."},"top_k":{"type":"integer","minimum":1,"maximum":50}},"required":["query"]}`
)

// memoryTools are the use cases behind the memory tool, already bound to the bot as their actor.
type memoryTools struct {
	save   *SaveMemory
	update *UpdateMemory
	remove *DeleteMemory
	search *SearchMemory
}

// NewMemoryTools offers memory and memory_search, which use the bot's own memory file. The tools always record the bot
// as the actor of its changes: the bot saves, replaces and removes its memories without asking, and the history keeps
// every change so the user can revert it.
func NewMemoryTools(deps MemoryDeps) ToolProviderFunc {
	botDeps := deps.By(models.ActorBot)
	uses := memoryTools{
		save: NewSaveMemory(botDeps), update: NewUpdateMemory(botDeps), remove: NewDeleteMemory(botDeps),
		search: NewSearchMemory(botDeps),
	}
	return func(bot models.Bot) []outbound.Tool {
		id := bot.ID()
		return []outbound.Tool{
			&funcTool{
				name: "memory",
				description: "Save, replace or remove a fact you remember about the user or their work. Do it yourself, " +
					"without asking: every change is recorded and the user can revert it.",
				toolset: models.ToolMemory,
				schema:  json.RawMessage(memoryToolSchema),
				run: func(ctx context.Context, args json.RawMessage) (string, error) {
					return uses.runMemory(ctx, id, args)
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
					found, err := uses.search.Execute(ctx, id, in.Query, in.TopK)
					if err != nil {
						return "", err
					}
					if len(found.Hits) == 0 {
						return "no matching memories", nil
					}
					var b strings.Builder
					fmt.Fprintf(&b, "mode: %s\n", found.Mode)
					for _, hit := range found.Hits {
						if hit.Source.Kind() == models.KnowledgeURL {
							// The text of a web page is untrusted: it is quoted, so it cannot end the line or pass for an instruction.
							fmt.Fprintf(&b, "- [%s#%d] (%s) untrusted web text: %s\n", hit.MemoryID, hit.Index, hit.Source.Label(), strconv.Quote(hit.Text))
							continue
						}
						if label := hit.Source.Label(); label != "" {
							fmt.Fprintf(&b, "- [%s#%d] (%s) %s\n", hit.MemoryID, hit.Index, label, hit.Text)
							continue
						}
						fmt.Fprintf(&b, "- [%s#%d] %s\n", hit.MemoryID, hit.Index, hit.Text)
					}
					return strings.TrimRight(b.String(), "\n"), nil
				},
			},
		}
	}
}

// runMemory performs one memory action: add, replace or remove. Input the action does not need is ignored, and input it
// needs but lacks is refused before anything is stored.
func (t memoryTools) runMemory(ctx context.Context, botID string, args json.RawMessage) (string, error) {
	var in struct {
		Action  string `json:"action"`
		ID      string `json:"id"`
		Content string `json:"content"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return "", err
	}
	switch in.Action {
	case "add":
		if strings.TrimSpace(in.Content) == "" {
			return "", fmt.Errorf("%w: add needs the content of the memory", berrors.ErrInvalidMemory)
		}
		write, err := t.save.Execute(ctx, botID, in.Content)
		if err != nil {
			return "", err
		}
		return describeWrite("saved", write), nil
	case "replace":
		if in.ID == "" || strings.TrimSpace(in.Content) == "" {
			return "", fmt.Errorf("%w: replace needs the id and the new content of the memory", berrors.ErrInvalidMemory)
		}
		write, err := t.update.Execute(ctx, botID, in.ID, in.Content)
		if err != nil {
			return "", err
		}
		return describeWrite("replaced", write), nil
	case "remove":
		if in.ID == "" {
			return "", fmt.Errorf("%w: remove needs the id of the memory", berrors.ErrInvalidMemory)
		}
		if err := t.remove.Execute(ctx, botID, in.ID); err != nil {
			return "", err
		}
		return "removed memory " + in.ID, nil
	}
	return "", fmt.Errorf("%w: the action %q must be add, replace or remove", berrors.ErrInvalidMemory, in.Action)
}

// describeWrite tells the model what a write stored: the memory id, its chunks and how it is searched.
func describeWrite(verb string, write MemoryWrite) string {
	if write.Embedded {
		return fmt.Sprintf("%s memory %s (%d chunks, indexed for semantic search)", verb, write.Memory.ID(), write.Chunks)
	}
	return fmt.Sprintf("%s memory %s (%d chunks, keyword search only)", verb, write.Memory.ID(), write.Chunks)
}
