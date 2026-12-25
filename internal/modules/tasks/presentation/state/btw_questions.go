package state

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// BtwConversationView is one btw conversation of a task as the list and the window draw it: its turns, oldest first, and
// when its first question was asked. ID names it in the list and is the address of its window; it is the id of the first
// question, which does not change when a follow-up is asked.
type BtwConversationView struct {
	ID      string
	AskedAt string
	Turns   []BtwTurnView
}

// Streaming reports whether a turn of the conversation is still being written.
func (c BtwConversationView) Streaming() bool {
	for _, turn := range c.Turns {
		if turn.Status == BtwStreaming {
			return true
		}
	}
	return false
}

// Last is the newest turn of the conversation: the one the card of the list shows. It is zero when there is no turn.
func (c BtwConversationView) Last() BtwTurnView {
	if len(c.Turns) == 0 {
		return BtwTurnView{}
	}
	return c.Turns[len(c.Turns)-1]
}

// BtwQuestionsView is the list of the btw conversations of a task: one card per conversation, the one with the newest turn
// first, and how many answers are still being written. CanAsk says the task takes new questions, which is when the list offers
// the ask box. Scope is the page instance the list answers to.
type BtwQuestionsView struct {
	Scope         string
	TaskID        string
	Conversations []BtwConversationView
	Answering     int
	CanAsk        bool
}

// BtwListSummary is what the actions tab needs of the list: whether it offers the entry, and how many answers are being
// written, which the entry shows as its badge.
type BtwListSummary struct {
	Offered   bool
	Answering int
}

// BtwQuestionPage is the window of one conversation. Found is false when the task has no such conversation. CanAsk says the
// window offers its box for a follow-up, the same rule as the list's box.
type BtwQuestionPage struct {
	Scope        string
	TaskID       string
	Conversation BtwConversationView
	Found        bool
	CanAsk       bool
}

// NewBtwQuestionsView builds the list of a task from its conversations, in the order they are given.
func NewBtwQuestionsView(scope string, taskID string, conversations []BtwConversationView, canAsk bool) BtwQuestionsView {
	return BtwQuestionsView{
		Scope:         scope,
		TaskID:        taskID,
		Conversations: conversations,
		Answering:     countAnswering(conversations),
		CanAsk:        canAsk,
	}
}

// NewBtwListSummary tells what the entry of the list offers: the entry shows when the runtime answers btw questions, or
// when the task has conversations to consult, which a finished task keeps.
func NewBtwListSummary(canBtw bool, conversations []BtwConversationView) BtwListSummary {
	return BtwListSummary{Offered: canBtw || len(conversations) > 0, Answering: countAnswering(conversations)}
}

// countAnswering is the number of turns, in all the conversations, whose answer is still being written.
func countAnswering(conversations []BtwConversationView) int {
	count := 0
	for _, conversation := range conversations {
		for _, turn := range conversation.Turns {
			if turn.Status == BtwStreaming {
				count++
			}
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

// BtwQuestionBodyPath is the address of the turns of a conversation alone: what its window asks for when they refresh.
func BtwQuestionBodyPath(taskID string, questionID string, scope string) string {
	return ScopedPath(TaskPath(taskID)+"/question-body/"+url.PathEscape(questionID), scope)
}

// BtwFollowUpPath is the address the box of a window posts its follow-up to. The answer is the notice of the box.
func BtwFollowUpPath(taskID string, questionID string, scope string) string {
	return ScopedPath(TaskPath(taskID)+"/questions/"+url.PathEscape(questionID)+"/ask", scope)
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

// BtwQuestionBodyID is the id of the window of a conversation in a scope.
func BtwQuestionBodyID(scope string) string {
	return Scoped("btw-question-body", scope)
}

// BtwTurnsID is the id of the turns of a window in a scope: the element that refreshes while its answer is written. The box
// of the window is outside it, so a refresh never clears what the reader types.
func BtwTurnsID(scope string) string {
	return Scoped("btw-turns", scope)
}

// BtwNoticeID is the id of the notice of the box of a window in a scope: where a refused follow-up shows why.
func BtwNoticeID(scope string) string {
	return Scoped("btw-notice", scope)
}

// btwQuestionTitleRunes is the longest title a question takes in its tab, the ellipsis included.
const btwQuestionTitleRunes = 40

// BtwQuestionTitle is the title of the tab of a conversation: the text of its first question on one line, cut with an
// ellipsis when it is long.
func BtwQuestionTitle(question string) string {
	line := strings.Join(strings.Fields(question), " ")
	if utf8.RuneCountInString(line) <= btwQuestionTitleRunes {
		return line
	}
	return string([]rune(line)[:btwQuestionTitleRunes-1]) + "…"
}
