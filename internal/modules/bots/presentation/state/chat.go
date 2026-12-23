package state

import "net/url"

// BotChatPattern is the chat tab of one bot, opened from the bot's page.
const BotChatPattern = "/bots/bot/{id}/chat"

// BotChatSessionPattern is the chat tab with one conversation open. It is a path, not a query, so the tab registry can read it.
const BotChatSessionPattern = "/bots/bot/{id}/chat/s/{session}"

// BotChatURL is the chat tab of one bot.
func BotChatURL(id string) string { return botURL(id, "/chat") }

// BotChatOpenURL is the chat tab with one conversation open: the link a conversation carries without scripts.
func BotChatOpenURL(id string, sessionID string) string {
	if sessionID == "" {
		return BotChatURL(id)
	}
	return botURL(id, "/chat/s/"+url.PathEscape(sessionID))
}

// BotChatScreenURL is the chat screen of one bot with the conversation open: sessionID empty is a new conversation.
func BotChatScreenURL(id string, sessionID string) string {
	return withChatSession(botURL(id, "/chat/screen"), sessionID)
}

// BotChatLiveURL is the log of one conversation, which the page polls while an answer runs.
func BotChatLiveURL(id string, sessionID string) string {
	return withChatSession(botURL(id, "/chat/live"), sessionID)
}

// BotChatSessionsURL is the conversation list of one bot. It polls itself while an answer runs in any conversation, so a
// "running" mark never outlives its answer.
func BotChatSessionsURL(id string, sessionID string) string {
	return withChatSession(botURL(id, "/chat/sessions"), sessionID)
}

// BotChatSessionsID is the conversation list: the element that polls, and morphs its own content.
func BotChatSessionsID(id string) string { return screenHostID("bot-chat-sessions", id) }

// BotChatSendURL sends a message to the bot.
func BotChatSendURL(id string) string { return botURL(id, "/chat/send") }

// BotChatStopURL asks the answer of one conversation to stop.
func BotChatStopURL(id string, sessionID string) string {
	return botURL(id, "/chat/"+url.PathEscape(sessionID)+"/stop")
}

// BotChatHostID is the element the chat screen is drawn in. Every action replaces it with the whole screen.
func BotChatHostID(id string) string { return screenHostID("bot-chat", id) }

// BotChatLogID is the log of the open conversation. It is the element that polls, and it keeps its place across the polls, so
// its scroll position stays where the reader left it.
func BotChatLogID(id string) string { return screenHostID("bot-chat-log", id) }

// withChatSession adds the conversation to a chat path, when there is one.
func withChatSession(path string, sessionID string) string {
	if sessionID == "" {
		return path
	}
	return path + "?session=" + url.QueryEscape(sessionID)
}

// ChatRole says who wrote a row of the conversation.
type ChatRole string

const (
	// ChatRoleUser is the message of the user.
	ChatRoleUser ChatRole = "user"
	// ChatRoleAssistant is the answer of the bot.
	ChatRoleAssistant ChatRole = "assistant"
	// ChatRoleTool is the output of a tool the bot called.
	ChatRoleTool ChatRole = "tool"
	// ChatRoleNote is what iworkflow recorded about a turn: it was stopped, interrupted, failed or empty.
	ChatRoleNote ChatRole = "note"
)

// Problem values of the chat screen. The handlers name the refusal; the components write it in the page's language.
const (
	// ProblemTurnInProgress means the conversation already has an answer in progress; the message was kept, not sent.
	ProblemTurnInProgress Problem = "turn_in_progress"
	// ProblemEmptyMessage means the message was blank.
	ProblemEmptyMessage Problem = "empty_message"
	// ProblemNothingToStop means the conversation has no answer in progress.
	ProblemNothingToStop Problem = "nothing_to_stop"
	// ProblemChatStopped means the chat is not running.
	ProblemChatStopped Problem = "chat_stopped"
	// ProblemSessionMissing means the conversation does not exist, or it is a scheduled run.
	ProblemSessionMissing Problem = "session_missing"
)

// NoticeChatStopping confirms that the answer in progress is being stopped; it ends when the answer does.
const NoticeChatStopping Notice = "chat_stopping"

// ChatSessionRow is one conversation of the list.
type ChatSessionRow struct {
	ID      string
	Title   string
	Started string
	// Active is true for the conversation on screen.
	Active bool
	// Running is true while the conversation has an answer in progress.
	Running bool
}

// ChatMessageRow is one row of the conversation. Text is the message, the answer, the tool output or the note's detail.
type ChatMessageRow struct {
	Role ChatRole
	Text string
	// Tool and ToolStatus are the name and status of a tool output.
	Tool       string
	ToolStatus string
	// NoteCode is the code of a note: stopped, interrupted, empty or failed.
	NoteCode string
}

// ChatScreen is the chat tab of one bot: the conversations, the open one and its log, and the outcome of the last action.
type ChatScreen struct {
	BotID     string
	BotName   string
	BotPaused bool
	// Missing is true when the bot no longer exists.
	Missing bool
	// Sessions is the list of conversations, newest first; SessionsFailure says why it could not be read.
	Sessions        []ChatSessionRow
	SessionsFailure string
	// SessionID is the open conversation; empty is a new one. SessionTitle is its title in the list.
	SessionID    string
	SessionTitle string
	// Messages is the log of the open conversation; Limited says older messages are left out.
	Messages        []ChatMessageRow
	Limited         bool
	MessagesFailure string
	// Running is true while the open conversation has an answer in progress.
	Running bool
	// Pending is how many permission requests of this bot await the user.
	Pending        int
	PendingFailure string
	// Draft is the message a refused send keeps in the composer, so it is not lost.
	Draft   string
	Notice  Notice
	Problem Problem
	Failure string
}
