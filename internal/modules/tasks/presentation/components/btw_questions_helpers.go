package components

import (
	"context"

	"github.com/a-h/templ"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// btwQuestionsTrigger is what refreshes the list: the task stream, and every 600 ms while an answer is written.
func btwQuestionsTrigger(view state.BtwQuestionsView) string {
	trigger := state.BodyActivityTrigger(view.TaskID)
	if view.Answering > 0 {
		trigger += ", every 600ms"
	}
	return trigger
}

// BtwQuestionsTabTitle is the title of the dock tab of the list of the btw questions of a task.
func BtwQuestionsTabTitle(ctx context.Context) string {
	return msgBtwQuestions.T(ctx)
}

// btwEntryAttrs makes the entry ask for itself while an answer is written. An idle entry carries no refresh.
func btwEntryAttrs(scope string, taskID string, summary state.BtwListSummary) templ.Attributes {
	if summary.Answering == 0 {
		return templ.Attributes{}
	}
	return templ.Attributes{
		"hx-get":     state.BtwEntryPath(taskID, scope),
		"hx-trigger": "every 600ms",
		"hx-sync":    "this:replace",
		"hx-target":  "this",
		"hx-swap":    "morph:outerHTML",
	}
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
