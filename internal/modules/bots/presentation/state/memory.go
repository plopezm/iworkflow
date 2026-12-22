package state

import "net/url"

// BotMemoryURL is the memory tab of one bot.
func BotMemoryURL(id string) string { return botURL(id, "/memory") }

// BotMemoryScreenURL is the memory screen of one bot without its editor.
func BotMemoryScreenURL(id string) string { return botURL(id, "/memory/screen") }

// BotMemoryEditorURL is the memory editor of one bot: a new memory when memoryID is empty.
func BotMemoryEditorURL(id string, memoryID string) string {
	editor := botURL(id, "/memory/editor")
	if memoryID == "" {
		return editor
	}
	return editor + "?memory=" + url.QueryEscape(memoryID)
}

// BotMemorySaveURL saves a memory: a new one, or the one the form names.
func BotMemorySaveURL(id string) string { return botURL(id, "/memory/save") }

// BotMemoryDeleteURL deletes one memory of a bot.
func BotMemoryDeleteURL(id string, memoryID string) string {
	return botURL(id, "/memory/"+url.PathEscape(memoryID)+"/delete")
}

// MemoryScreen is the memory tab of one bot: its memories, or the editor of one, with the outcome of the last action.
type MemoryScreen struct {
	BotID   string
	BotName string
	Rows    []MemoryRow
	// Editor is the form of a memory; nil shows the list.
	Editor *MemoryForm
	Notice Notice
	// NoticeDetail says why a memory was kept without its vector.
	NoticeDetail string
	Failure      string
}

// MemoryRow is one memory of the list. Content is the text as stored.
type MemoryRow struct {
	ID        string
	Content   string
	UpdatedAt string
}

// MemoryForm is the editor of a memory. An empty ID is a new memory.
type MemoryForm struct {
	ID      string
	Content string
}
