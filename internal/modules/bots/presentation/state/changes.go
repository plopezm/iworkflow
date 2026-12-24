package state

import "net/url"

// ChangesOpenHeader is the request header the page sends with the id of a bot whose change history is open on the page. An
// answer to a change of that bot's memory or skills refreshes the history out of band only when the header names the bot.
const ChangesOpenHeader = "X-Bots-History-Open"

// BotChangesPattern is the change history tab of one bot, opened from the bot's page.
const BotChangesPattern = "/bots/bot/{id}/changes"

// BotChangesURL is the change history tab of one bot.
func BotChangesURL(id string) string { return botURL(id, "/changes") }

// BotChangesScreenURL is the change history of one bot without any confirmation open.
func BotChangesScreenURL(id string) string { return botURL(id, "/changes/screen") }

// BotChangeConfirmURL opens the confirmation of undoing one change. It changes nothing.
func BotChangeConfirmURL(id string, changeID string) string {
	return botURL(id, "/changes/"+url.PathEscape(changeID)+"/confirm")
}

// BotChangeRevertURL undoes one change. It is only sent from the confirmation.
func BotChangeRevertURL(id string, changeID string) string {
	return botURL(id, "/changes/"+url.PathEscape(changeID)+"/revert")
}

// BotChangesHostID is the element the change history is drawn in. Every action replaces it with the whole screen.
func BotChangesHostID(id string) string { return screenHostID("bot-changes", id) }

// BotChangesStatusID is the notice place of the change history. It is inside the host, so an outcome is announced when it
// changes.
func BotChangesStatusID(id string) string { return screenHostID("bot-changes-status", id) }

// ChangesLimit is how many of the newest changes the history shows.
const ChangesLimit = 50

// Notice of the change history.
const (
	// NoticeChangeReverted confirms an undone change; the undo is recorded as a change of its own.
	NoticeChangeReverted Notice = "change_reverted"
)

// Problems of the change history: refusals the screen explains in the language of the page.
const (
	// ProblemChangeNotFound means the change is not in the bot's history (any more).
	ProblemChangeNotFound Problem = "change_not_found"
	// ProblemChangeReverted means the change was already undone.
	ProblemChangeReverted Problem = "change_reverted_before"
	// ProblemRevertConflict means the memory or skill changed after the change: the later work is kept.
	ProblemRevertConflict Problem = "revert_conflict"
	// ProblemBotNotFound means the bot was deleted, so its history is gone with it (the screen may have been open meanwhile).
	ProblemBotNotFound Problem = "bot_not_found"
)

// ChangeField is one part of a stored state, shown as text. Key says which part it is; Value is the text as stored.
type ChangeField struct {
	Key   string
	Value string
}

// ChangeRow is one change of the history, newest first. Times are already formatted for the screen.
type ChangeRow struct {
	ID string
	// Entity is "memory" or "skill"; Action is "create", "update" or "delete"; Actor is "bot" or "user".
	Entity string
	Action string
	Actor  string
	At     string
	// Summary is the text the change left in the entity (a memory's text, a skill's name); empty when it cannot be read.
	Summary string
	// Before and After are the states of the entity around the change, as the history keeps them.
	Before []ChangeField
	After  []ChangeField
	// Unreadable says a stored state does not decode: it is shown as such and is never guessed.
	Unreadable bool
	// Reverted says the change was undone already; Reverts says this change is itself an undo of an earlier one.
	Reverted bool
	Reverts  bool
	// CanUndo says the change can be undone from the list; Confirming says its confirmation is open now.
	CanUndo    bool
	Confirming bool
}

// ChangesScreen is the change history of one bot, with the outcome of the last action. Problem names a refusal of the last
// action and Failure carries any other error of it. ListFailure says why the list could not be read.
type ChangesScreen struct {
	BotID   string
	BotName string
	Rows    []ChangeRow
	// Limited says the history holds more changes than the list shows: the older ones are not listed here.
	Limited     bool
	ListFailure string
	Notice      Notice
	Problem     Problem
	Failure     string
}
