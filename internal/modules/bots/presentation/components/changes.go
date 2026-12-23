package components

import "iworkflow/internal/modules/bots/presentation/state"

// changesHost is the selector of the change history. Every action replaces it with the whole history.
func changesHost(botID string) string { return hostSelector(state.BotChangesHostID(botID)) }

// changesHeadingID is the id of the heading of the history: the focus goes there after an action that replaces the panel.
func changesHeadingID(botID string) string { return state.BotChangesHostID(botID) + "-heading" }

// changeQuestionID is the id of the question an undo asks, one per change.
func changeQuestionID(changeID string) string { return domID("change-question", changeID) }
