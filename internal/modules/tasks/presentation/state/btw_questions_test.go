package state_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// question is a btw question of the list with the given status; its text and answer are not what the rules look at.
func question(status state.BtwStatus) state.BtwQuestionView {
	return state.BtwQuestionView{ID: "q", Turn: state.BtwTurnView{Question: "¿Qué hace?", Status: status}}
}

func TestBtwQuestionPathsAddressTheListTheAnswerAndTheirBodies(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "/tasks/t1/questions", state.BtwQuestionsTabPath("t1"))
	assert.Equal(t, "/tasks/t1/questions-body?scope=abc", state.BtwQuestionsBodyPath("t1", "abc"))
	assert.Equal(t, "/tasks/t1/questions-body", state.BtwQuestionsBodyPath("t1", ""))
	assert.Equal(t, "/tasks/t1/questions/q1", state.BtwQuestionTabPath("t1", "q1"))
	assert.Equal(t, "/tasks/t1/question-body/q1?scope=abc", state.BtwQuestionBodyPath("t1", "q1", "abc"))
	assert.Equal(t, "/tasks/t1/btw-entry?scope=abc", state.BtwEntryPath("t1", "abc"))
	assert.Equal(t, "/tasks/t1/questions-ask?scope=abc", state.BtwQuestionsAskPath("t1", "abc"))
}

// The entry offers the list when the runtime answers btw questions, and also when the task has questions to consult
// (a finished task keeps them).
func TestBtwListSummaryOffersTheEntryWhenAskableOrWhenQuestionsExist(t *testing.T) {
	t.Parallel()

	assert.False(t, state.NewBtwListSummary(false, nil).Offered, "no btw runtime and no question: no entry")
	assert.True(t, state.NewBtwListSummary(true, nil).Offered, "a runtime that answers btw offers the entry")
	assert.True(t, state.NewBtwListSummary(false, []state.BtwQuestionView{question(state.BtwDone)}).Offered,
		"a task without btw keeps its questions consultable")
}

func TestBtwListSummaryCountsTheAnswersStillBeingWritten(t *testing.T) {
	t.Parallel()

	summary := state.NewBtwListSummary(true, []state.BtwQuestionView{
		question(state.BtwStreaming), question(state.BtwDone), question(state.BtwStreaming), question(state.BtwFailed),
	})

	assert.Equal(t, 2, summary.Answering)
}

func TestBtwQuestionsViewCountsTheAnswersStillBeingWritten(t *testing.T) {
	t.Parallel()

	view := state.NewBtwQuestionsView("s1", "t1", []state.BtwQuestionView{question(state.BtwStreaming), question(state.BtwFailed)}, true)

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
