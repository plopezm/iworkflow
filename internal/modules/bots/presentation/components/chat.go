package components

import (
	"strconv"

	"iworkflow/internal/modules/bots/presentation/state"
)

// chatRefreshTrigger is the poll of the log: every two seconds, only while the conversation has an answer in progress
// (data-running, which each poll renders again), while the tab is shown, and with no fetch in flight. An idle conversation
// costs nothing, and a finished answer stops the poll at the next answer.
const chatRefreshTrigger = "every 2s [this.dataset.running === 'true' && !document.hidden && this.offsetParent !== null && !this.classList.contains('htmx-request')]"

// chatListRefreshTrigger is the poll of the conversation list: every two seconds, only while an answer runs in one of its
// conversations (data-any-running, which each poll renders again), with the same guards as the log.
const chatListRefreshTrigger = "every 2s [this.dataset.anyRunning === 'true' && !document.hidden && this.offsetParent !== null && !this.classList.contains('htmx-request')]"

// anyRunning says whether an answer runs in one of the conversations listed.
func anyRunning(rows []state.ChatSessionRow) bool {
	for _, row := range rows {
		if row.Running {
			return true
		}
	}
	return false
}

// chatHost is the selector of the chat screen. Every action replaces it with the whole screen.
func chatHost(botID string) string { return hostSelector(state.BotChatHostID(botID)) }

// chatHeadingID is the id of the conversation heading: the focus goes there when a conversation is opened.
func chatHeadingID(botID string) string { return state.BotChatHostID(botID) + "-heading" }

// chatLogSelector is the selector of the log of the open conversation. A stop replaces the log alone.
func chatLogSelector(botID string) string { return hostSelector(state.BotChatLogID(botID)) }

// chatStatusID is the status place of the chat screen. It stays inside the host, so an outcome is announced when it changes.
func chatStatusID(botID string) string { return state.BotChatHostID(botID) + "-status" }

// chatSidebarID labels the list of conversations.
func chatSidebarID(botID string) string { return state.BotChatHostID(botID) + "-conversations" }

// chatComposerID is the composer of the chat, one per bot.
func chatComposerID(botID string) string { return domID("chat-composer", botID) }

// chatHintID describes the composer's keys to assistive technology.
func chatHintID(botID string) string { return state.BotChatHostID(botID) + "-hint" }

// intText is a count as text.
func intText(n int) string { return strconv.Itoa(n) }

// chatToolClass is the class of a tool's bubble: the app's tool bubble, marked with the status the tool output records.
func chatToolClass(status string) string {
	switch status {
	case "ok":
		return "tool tool-ok"
	case "error":
		return "tool tool-error"
	}
	return "tool"
}
