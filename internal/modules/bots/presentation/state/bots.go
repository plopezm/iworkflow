package state

import "net/url"

// Tab paths of the bots screens. The list is one tab; each bot has a detail tab, and its memory and skills tabs, which
// the detail links to. The dock opens them.
const (
	BotsPath         = "/bots"
	BotPattern       = "/bots/bot/{id}"
	BotMemoryPattern = "/bots/bot/{id}/memory"
	BotSkillsPattern = "/bots/bot/{id}/skills"
)

// Endpoints of the list. A bot's endpoints are built by the URL helpers below.
const (
	BotsScreenPath = "/bots/screen"
	BotEditorPath  = "/bots/editor"
	BotSavePath    = "/bots/save"
	// BotModelsPath answers the model select of one role of the bot form (see BotModelsURL).
	BotModelsPath = "/bots/models"
)

// BotModelsURL is the list of the models of one role ("chat" or "embedding") of the bot form whose key is the bot id (empty for a
// new bot). The form sends the provider and the model of the role with the request, under the names of its selects.
func BotModelsURL(role string, key string) string {
	return BotModelsPath + "?" + url.Values{"key": {key}, "role": {role}}.Encode()
}

// BotsListHostID is the element the list screen is drawn in. Every list action replaces it with the whole screen.
const BotsListHostID = "bots-list"

// BotsRowsID is the container of the list's rows. A change made on a bot's page replaces it out of band, by morph, so the list
// the dock keeps shows the bots as they are now.
const BotsRowsID = "bots-rows"

// BotDetailHostID is the element of the detail screen of one bot.
func BotDetailHostID(id string) string { return screenHostID("bot-detail", id) }

// BotHeaderID is the header of one bot's screens. An answer that changes the bot sends it out of band, so it morphs in place.
func BotHeaderID(id string) string { return screenHostID("bot-header", id) }

// BotMemoryHostID is the element of the memory screen of one bot.
func BotMemoryHostID(id string) string { return screenHostID("bot-memory", id) }

// BotSkillsHostID is the element of the skills screen of one bot.
func BotSkillsHostID(id string) string { return screenHostID("bot-skills", id) }

// screenHostID is the element of one bot screen. It carries the bot id, so two open bots never share an element. An id
// that is not a safe name (ASCII letters, digits, '-' and '_', at most 64) gets the bare prefix, which no real id
// produces, so the id never reaches a selector.
func screenHostID(prefix string, id string) string {
	if !safeID(id) {
		return prefix
	}
	return prefix + "-" + id
}

func safeID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// botURL is the path of one part of a bot's screens.
func botURL(id string, rest string) string {
	return BotsPath + "/bot/" + url.PathEscape(id) + rest
}

// BotURL is the detail tab of one bot.
func BotURL(id string) string { return botURL(id, "") }

// BotScreenURL is the detail screen of one bot without its editor.
func BotScreenURL(id string) string { return botURL(id, "/screen") }

// BotEditorURL is the detail screen of one bot with its editor open.
func BotEditorURL(id string) string { return botURL(id, "/editor") }

// BotSaveURL saves the edited bot.
func BotSaveURL(id string) string { return botURL(id, "/save") }

// BotDeleteURL deletes the bot.
func BotDeleteURL(id string) string { return botURL(id, "/delete") }

// Notices of the bot, memory and skill screens. The type and the provider notices are in state.go.
const (
	// NoticeBotCreated confirms a created bot.
	NoticeBotCreated Notice = "bot_created"
	// NoticeBotSaved confirms a saved bot.
	NoticeBotSaved Notice = "bot_saved"
	// NoticeBotDeleted confirms a deleted bot.
	NoticeBotDeleted Notice = "bot_deleted"
	// NoticeMemorySaved confirms a saved memory.
	NoticeMemorySaved Notice = "memory_saved"
	// NoticeMemorySavedLexical confirms a saved memory whose vector could not be computed: it is found by keywords only.
	NoticeMemorySavedLexical Notice = "memory_saved_lexical"
	// NoticeMemoryDeleted confirms a deleted memory.
	NoticeMemoryDeleted Notice = "memory_deleted"
	// NoticeSkillSaved confirms a saved skill.
	NoticeSkillSaved Notice = "skill_saved"
	// NoticeSkillDeleted confirms a deleted skill.
	NoticeSkillDeleted Notice = "skill_deleted"
)

// ProviderOption is a provider offered by the bot editor's selects. Embeddings says it serves embeddings, so the embeddings select
// offers it.
type ProviderOption struct {
	ID         string
	Name       string
	Embeddings bool
}

// ModelField is the model select of one role of the bot form: a chat model or an embeddings model. Models are the ids the provider
// lists; Value is the model the form has, kept selectable even when the list does not offer it. Loading says the list is still to
// be asked for the field's provider, and Failure is why the list could not be read.
type ModelField struct {
	// Key is the bot id ("" for a new bot); Role is "chat" or "embedding".
	Key  string
	Role string
	// ProviderID is the provider the list is of; empty means no provider is chosen.
	ProviderID string
	Value      string
	Models     []string
	Loading    bool
	Failure    string
}

// BotsScreen is the bots list, or the editor of a new bot when Editor is set.
type BotsScreen struct {
	Rows      []BotView
	Providers []ProviderOption
	// Editor is the form of a new bot; nil shows the list.
	Editor  *BotForm
	Notice  Notice
	Failure string
}

// BotView is one bot as the screens show it. A bot holds no secret: its provider does.
type BotView struct {
	ID           string
	Name         string
	SystemPrompt string
	Paused       bool
	// ChatProviderID selects the provider in the editor; ChatProvider is its name for display.
	ChatProviderID string
	ChatProvider   string
	ChatModel      string
	Effort         string
	// EmbeddingProviderID is empty when the bot has no embeddings model.
	EmbeddingProviderID string
	EmbeddingProvider   string
	EmbeddingModel      string
	Workdir             string
	// Toolsets are the values of the enabled toolsets.
	Toolsets []string
}

// ToolsetOption is one toolset of the editor and whether the bot has it.
type ToolsetOption struct {
	Value   string
	Checked bool
}

// BotForm is the editor of a bot. Existing is true when it edits a stored bot, so the editor names it as such.
type BotForm struct {
	Existing            bool
	Name                string
	SystemPrompt        string
	ChatProviderID      string
	ChatModel           string
	Effort              string
	EmbeddingProviderID string
	EmbeddingModel      string
	// ChatModels and EmbeddingModels are the listings already at hand for the form's providers; ChatListed and EmbeddingListed say
	// they are. A field with its listing at hand shows it at once and asks for nothing.
	ChatModels      []string
	ChatListed      bool
	EmbeddingModels []string
	EmbeddingListed bool
	Workdir         string
	Toolsets        []ToolsetOption
	// Workspaces are the registered workspaces the editor offers; empty for a new bot, which assigns none.
	Workspaces []WorkspaceOption
	Paused     bool
}

// WorkspaceOption is one registered workspace in the editor of a bot. Visible says the bot may see it, Write says it may change
// its files, and Refused says it cannot be given to a bot (it is or contains the app data folder or the home folder).
type WorkspaceOption struct {
	ID      string
	Name    string
	Path    string
	Visible bool
	Write   bool
	Refused bool
}

// BotDetail is the page of one bot: its settings, or its editor, with the outcome of the last action.
type BotDetail struct {
	ID string
	// Bot is the stored bot; it is empty when Missing or Deleted.
	Bot BotView
	// Missing says no bot has the id.
	Missing bool
	// Deleted says the action removed the bot; the screen then only links back to the list.
	Deleted   bool
	Providers []ProviderOption
	Editor    *BotForm
	// Exceptions are the network exceptions of the bot, and the draft of the form that adds one.
	Exceptions     []ExceptionRow
	ExceptionDraft ExceptionRow
	// ExceptionsUnreadable says the exceptions could not be read: the section shows the failure, not an empty list.
	ExceptionsUnreadable bool
	Notice               Notice
	Failure              string
}
