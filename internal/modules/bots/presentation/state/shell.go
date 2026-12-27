package state

import "net/url"

// Sections are the global tabs of the bots screens: the list of bots and the screens that belong to no one bot. The section
// row shows them, and each one's endpoint answers the whole shell with that section open.
type Section string

const (
	// SectionBots is the list of bots and the editor of a new bot.
	SectionBots Section = "bots"
	// SectionProviders is the list of chat and embedding providers.
	SectionProviders Section = "providers"
	// SectionPermissions is the permission requests and grants.
	SectionPermissions Section = "permissions"
	// SectionWeb is the web search configuration.
	SectionWeb Section = "web"
)

// SectionOrder lists the global tabs in the order the row shows them.
func SectionOrder() []Section {
	return []Section{SectionBots, SectionProviders, SectionPermissions, SectionWeb}
}

// ParseSection returns the section a key names, and false for a key that names none.
func ParseSection(key string) (Section, bool) {
	for _, section := range SectionOrder() {
		if string(section) == key {
			return section, true
		}
	}
	return "", false
}

// SectionPath is the endpoint of one global section: the whole shell, with that section open.
func SectionPath(section Section) string { return "/bots/section/" + string(section) }

// BotTab is a tab of one bot's screens. The bot's tab row shows them in this order.
type BotTab string

const (
	// BotTabChat is the conversations of the bot.
	BotTabChat BotTab = "chat"
	// BotTabKnowledge is the memory and the skills of the bot.
	BotTabKnowledge BotTab = "knowledge"
	// BotTabAutomations is the schedules of the bot and their runs.
	BotTabAutomations BotTab = "automations"
	// BotTabConnections is the MCP servers of the bot.
	BotTabConnections BotTab = "connections"
	// BotTabHistory is the change history of the bot.
	BotTabHistory BotTab = "history"
	// BotTabSettings is the bot's settings: its editor, its network exceptions and its deletion.
	BotTabSettings BotTab = "settings"
)

// BotTabOrder lists the bot's tabs in the order the tab row shows them.
func BotTabOrder() []BotTab {
	return []BotTab{BotTabChat, BotTabKnowledge, BotTabAutomations, BotTabConnections, BotTabHistory, BotTabSettings}
}

// ParseBotTab returns the tab a key names, and false for a key that names none.
func ParseBotTab(key string) (BotTab, bool) {
	for _, tab := range BotTabOrder() {
		if string(tab) == key {
			return tab, true
		}
	}
	return "", false
}

// BotTabURL is the endpoint of one tab of a bot: the whole shell, with that tab open.
func BotTabURL(id string, tab BotTab) string { return botURL(id, "/tab/"+url.PathEscape(string(tab))) }

// BotPanelID is the id of the panel of one tab of a bot. The panel keeps it from one screen to the next, so a tab that the user
// left stays the same element when the user comes back to it, and the answer morphs it (S11).
func BotPanelID(id string, tab BotTab) string {
	return screenHostID("bot-panel", id) + "-" + string(tab)
}

// SectionRow is the global section row: the open section, and the number of open permission requests. A count of zero is
// not shown.
type SectionRow struct {
	Active  Section
	Pending int
}

// BotHeader is the header of one bot's screens and the tab that is open. A bot that cannot be read has an empty name.
type BotHeader struct {
	ID           string
	Name         string
	Paused       bool
	ChatProvider string
	ChatModel    string
	Active       BotTab
}
