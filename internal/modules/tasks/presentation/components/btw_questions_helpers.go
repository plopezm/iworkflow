package components

import (
	"context"

	"github.com/a-h/templ"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// btwQuestionsTrigger is what refreshes the list: the task stream, a question asked here or in another tab, and every
// 600 ms while an answer is written.
func btwQuestionsTrigger(view state.BtwQuestionsView) string {
	trigger := state.BodyActivityTrigger(view.TaskID) + ", " + state.BtwQuestionsChangedTrigger + ", " + state.BtwQuestionsStreamTrigger(view.TaskID)
	if view.Answering > 0 {
		trigger += ", every 600ms"
	}
	return trigger
}

// BtwQuestionsTabTitle is the title of the dock tab of the list of the btw questions of a task.
func BtwQuestionsTabTitle(ctx context.Context) string {
	return msgBtwQuestions.T(ctx)
}

// BtwQuestionFallbackTitle is the title of the tab of a question that cannot be read.
func BtwQuestionFallbackTitle(ctx context.Context) string {
	return msgBtwQuestionFallback.T(ctx)
}

// btwTurnsAttrs makes the turns of a window refresh: when a btw question is asked or changes, from any tab, and every 600 ms
// while an answer is written. Each refresh morphs the turns element itself, so the text grows in place.
func btwTurnsAttrs(page state.BtwQuestionPage) templ.Attributes {
	trigger := state.BtwQuestionsChangedTrigger + ", " + state.BtwQuestionsStreamTrigger(page.TaskID)
	if page.Found && page.Conversation.Streaming() {
		trigger += ", every 600ms"
	}
	return templ.Attributes{
		"hx-get":     state.BtwQuestionBodyPath(page.TaskID, page.Conversation.ID, page.Scope),
		"hx-trigger": trigger,
		"hx-sync":    "this:replace",
		"hx-target":  "this",
		"hx-swap":    "morph:outerHTML",
	}
}

// btwFirstQuestion is the question that named a conversation: its first turn. It is empty for a conversation without turns.
func btwFirstQuestion(conversation state.BtwConversationView) string {
	if len(conversation.Turns) == 0 {
		return ""
	}
	return conversation.Turns[0].Question
}

// btwEntryAttrs makes the entry ask for itself when a btw question is asked, and every 600 ms while an answer is written.
// An idle entry does not poll: the question announces itself.
func btwEntryAttrs(scope string, taskID string, summary state.BtwListSummary) templ.Attributes {
	trigger := state.BtwQuestionsChangedTrigger + ", " + state.BtwQuestionsStreamTrigger(taskID)
	if summary.Answering > 0 {
		trigger += ", every 600ms"
	}
	return templ.Attributes{
		"hx-get":     state.BtwEntryPath(taskID, scope),
		"hx-trigger": trigger,
		"hx-sync":    "this:replace",
		"hx-target":  "this",
		"hx-swap":    "morph:outerHTML",
	}
}

// btwFailureText is the line a failed question shows: its reason, or the plain failure when the reason is missing.
func btwFailureText(ctx context.Context, reason string) string {
	if reason != "" {
		return reason
	}
	return msgBtwFailed.T(ctx)
}

// btwQuestionStatusLabel is the readable status of a question: answering, answered or failed.
func btwQuestionStatusLabel(ctx context.Context, status state.BtwStatus) string {
	switch status {
	case state.BtwStreaming:
		return msgBtwAnswering.T(ctx)
	case state.BtwDone:
		return msgBtwAnswered.T(ctx)
	default:
		return msgBtwFailedStatus.T(ctx)
	}
}

// btwQuestionStatusVariant is the colour of the badge of a question status.
func btwQuestionStatusVariant(status state.BtwStatus) string {
	switch status {
	case state.BtwStreaming:
		return "info"
	case state.BtwDone:
		return "ok"
	default:
		return "error"
	}
}
