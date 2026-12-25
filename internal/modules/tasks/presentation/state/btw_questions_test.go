package state_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// conversation is a btw conversation of the list whose turns have the given statuses, in order; the texts are not what the
// rules look at.
func conversation(statuses ...state.BtwStatus) state.BtwConversationView {
	view := state.BtwConversationView{ID: "q"}
	for _, status := range statuses {
		view.Turns = append(view.Turns, state.BtwTurnView{Question: "¿Qué hace?", Status: status})
	}
	return view
}

func TestBtwQuestionPathsAddressTheListTheAnswerAndTheirBodies(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/tasks/t1/questions", state.BtwQuestionsTabPath("t1"))
	assert.Equal(t, "/tasks/t1/questions-body?scope=abc", state.BtwQuestionsBodyPath("t1", "abc"))
	assert.Equal(t, "/tasks/t1/questions-body", state.BtwQuestionsBodyPath("t1", ""))
	assert.Equal(t, "/tasks/t1/questions/q1", state.BtwQuestionTabPath("t1", "q1"))
	assert.Equal(t, "/tasks/t1/question-body/q1?scope=abc", state.BtwQuestionBodyPath("t1", "q1", "abc"))
	assert.Equal(t, "/tasks/t1/questions/q1/ask?scope=abc", state.BtwFollowUpPath("t1", "q1", "abc"))
	assert.Equal(t, "/tasks/t1/btw-entry?scope=abc", state.BtwEntryPath("t1", "abc"))
	assert.Equal(t, "/tasks/t1/questions-ask?scope=abc", state.BtwQuestionsAskPath("t1", "abc"))
}

// The entry offers the list when the runtime answers btw questions, and also when the task has questions to consult
// (a finished task keeps them).
func TestBtwListSummaryOffersTheEntryWhenAskableOrWhenQuestionsExist(t *testing.T) {
	t.Parallel()

	assert.False(t, state.NewBtwListSummary(false, nil).Offered, "no btw runtime and no question: no entry")
	assert.True(t, state.NewBtwListSummary(true, nil).Offered, "a runtime that answers btw offers the entry")
	assert.True(t, state.NewBtwListSummary(false, []state.BtwConversationView{conversation(state.BtwDone)}).Offered,
		"a task without btw keeps its questions consultable")
}

func TestBtwListSummaryCountsTheAnswersStillBeingWritten(t *testing.T) {
	t.Parallel()

	summary := state.NewBtwListSummary(true, []state.BtwConversationView{
		conversation(state.BtwStreaming, state.BtwDone), conversation(state.BtwStreaming), conversation(state.BtwFailed),
	})

	assert.Equal(t, 2, summary.Answering, "every streaming turn of every conversation counts")
}

// A conversation is streaming while one of its turns is written, and its card shows the newest turn.
func TestBtwConversationStreamsWhileATurnIsWrittenAndShowsItsNewestTurn(t *testing.T) {
	t.Parallel()

	view := conversation(state.BtwDone, state.BtwStreaming)
	assert.True(t, view.Streaming())
	assert.Equal(t, state.BtwStreaming, view.Last().Status)
	assert.False(t, conversation(state.BtwDone, state.BtwFailed).Streaming())
	assert.Equal(t, state.BtwFailed, conversation(state.BtwDone, state.BtwFailed).Last().Status)
	assert.Equal(t, state.BtwTurnView{}, state.BtwConversationView{}.Last())
}

func TestBtwQuestionsViewCountsTheAnswersStillBeingWritten(t *testing.T) {
	t.Parallel()

	view := state.NewBtwQuestionsView("s1", "t1", []state.BtwConversationView{conversation(state.BtwStreaming), conversation(state.BtwFailed)}, true)

	assert.Equal(t, 1, view.Answering)
	assert.True(t, view.CanAsk)
	assert.Equal(t, "s1", view.Scope)
}

// A question is named in its tab by its text on one line, cut when it is long.
func TestBtwQuestionTitleIsOneLineAndCutsLongQuestions(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "¿Qué hace el hook?", state.BtwQuestionTitle("¿Qué hace\nel   hook?"))
	assert.Equal(t, strings.Repeat("a", 39)+"…", state.BtwQuestionTitle(strings.Repeat("a", 60)))
}
