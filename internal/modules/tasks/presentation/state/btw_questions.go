package state

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// BtwQuestionView is one stored btw question of a task as the list and the answer tab draw it: its turn (question,
// answer, status and error) and the local time it was asked. ID names it in the list, in its tab and in the store.
type BtwQuestionView struct {
	ID      string
	AskedAt string
	Turn    BtwTurnView
}

// BtwQuestionsView is the list of the btw questions of a task: one card per question, newest first, and how many answers
// are still being written. CanAsk says the task takes new questions, which is when the list offers the ask box. Scope is
// the page instance the list answers to.
type BtwQuestionsView struct {
	Scope     string
	TaskID    string
	Questions []BtwQuestionView
	Answering int
	CanAsk    bool
}

// BtwListSummary is what the actions tab needs of the list: whether it offers the entry, and how many answers are being
// written, which the entry shows as its badge.
type BtwListSummary struct {
	Offered   bool
	Answering int
}

// BtwQuestionPage is the answer tab of one question. Found is false when the question is not one of the task.
type BtwQuestionPage struct {
	Scope    string
	TaskID   string
	Question BtwQuestionView
	Found    bool
}

// NewBtwQuestionsView builds the list of a task from its questions, in the order they are given.
func NewBtwQuestionsView(scope string, taskID string, questions []BtwQuestionView, canAsk bool) BtwQuestionsView {
	return BtwQuestionsView{
		Scope:     scope,
		TaskID:    taskID,
		Questions: questions,
		Answering: countAnswering(questions),
		CanAsk:    canAsk,
	}
}

// NewBtwListSummary tells what the entry of the list offers: the entry shows when the runtime answers btw questions, or
// when the task has questions to consult, which a finished task keeps.
func NewBtwListSummary(canBtw bool, questions []BtwQuestionView) BtwListSummary {
	return BtwListSummary{Offered: canBtw || len(questions) > 0, Answering: countAnswering(questions)}
}

// countAnswering is the number of questions whose answer is still being written.
func countAnswering(questions []BtwQuestionView) int {
	count := 0
	for _, question := range questions {
		if question.Turn.Status == BtwStreaming {
			count++
		}
	}
	return count
}

// BtwQuestionsChangedEvent is the event an answer to a new btw question announces (HX-Trigger). The list and the btw entry
// listen to it on the body, so a question asked from the composer or from the ask box shows in both without a reload.
const BtwQuestionsChangedEvent = "btw-questions-changed"

// BtwQuestionsChangedTrigger is the htmx trigger of an element that refreshes when a btw question is asked.
const BtwQuestionsChangedTrigger = BtwQuestionsChangedEvent + " from:body"

// BtwQuestionsStreamEvent is the page stream event that tells the open lists of a task that one of its btw questions was
// stored or answered, from any browser tab. Its data is the task id.
const BtwQuestionsStreamEvent = "btw-questions"

// BtwQuestionsStreamTrigger is the htmx trigger of the lists of a task that refresh on that stream event for the task.
func BtwQuestionsStreamTrigger(taskID string) string {
	return "sse:" + BtwQuestionsStreamEvent + "[event.detail.data=='" + taskID + "'] from:body delay:300ms"
}

// BtwQuestionsTabPattern is the dock pattern of the list of the btw questions of a task.
const BtwQuestionsTabPattern = "/tasks/{id}/questions"

// BtwQuestionTabPattern is the dock pattern of the answer tab of one question.
const BtwQuestionTabPattern = "/tasks/{id}/questions/{question}"

// BtwQuestionsTabPath is the address of the dock tab that lists the btw questions of a task.
func BtwQuestionsTabPath(taskID string) string {
	return TaskPath(taskID) + "/questions"
}

// BtwQuestionsBodyPath is the address of the list alone: what the list asks for when it refreshes.
func BtwQuestionsBodyPath(taskID string, scope string) string {
	return ScopedPath(TaskPath(taskID)+"/questions-body", scope)
}

// BtwQuestionTabPath is the address of the dock tab that shows the answer of one question.
func BtwQuestionTabPath(taskID string, questionID string) string {
	return TaskPath(taskID) + "/questions/" + url.PathEscape(questionID)
}

// BtwQuestionBodyPath is the address of the answer alone: what the answer tab asks for when it refreshes.
func BtwQuestionBodyPath(taskID string, questionID string, scope string) string {
	return ScopedPath(TaskPath(taskID)+"/question-body/"+url.PathEscape(questionID), scope)
}

// BtwQuestionsAskPath is the address the ask box of the list posts its question to. The answer is the list again.
func BtwQuestionsAskPath(taskID string, scope string) string {
	return ScopedPath(TaskPath(taskID)+"/questions-ask", scope)
}

// BtwEntryPath is the address of the btw entry of the actions alone: what the entry asks for while an answer is written.
func BtwEntryPath(taskID string, scope string) string {
	return ScopedPath(TaskPath(taskID)+"/btw-entry", scope)
}

// BtwEntryID is the id of the btw entry of the actions in a scope.
func BtwEntryID(scope string) string {
	return Scoped("btw-entry", scope)
}

// BtwQuestionsListID is the id of the list of the btw questions in a scope: the element that refreshes and that the ask
// box answers into.
func BtwQuestionsListID(scope string) string {
	return Scoped("btw-questions-list", scope)
}

// BtwQuestionBodyID is the id of the answer tab of a question in a scope.
func BtwQuestionBodyID(scope string) string {
	return Scoped("btw-question-body", scope)
}

// btwQuestionTitleRunes is the longest title a question takes in its tab, the ellipsis included.
const btwQuestionTitleRunes = 40

// BtwQuestionTitle is the title of the tab of a question: its text on one line, cut with an ellipsis when it is long.
func BtwQuestionTitle(question string) string {
	line := strings.Join(strings.Fields(question), " ")
	if utf8.RuneCountInString(line) <= btwQuestionTitleRunes {
		return line
	}
	return string([]rune(line)[:btwQuestionTitleRunes-1]) + "…"
}
