package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// listQuestion is one conversation of the list with a single question: a finished one answers its text, a streaming one has
// none yet.
func listQuestion(id string, text string, status state.BtwStatus, answer string) state.BtwConversationView {
	return state.BtwConversationView{
		ID:      id,
		AskedAt: "2026-12-22 10:15",
		Turns:   []state.BtwTurnView{{Question: text, Answer: answer, Status: status}},
	}
}

// The list refreshes itself with a morph, so the reader keeps its focus and scroll, and it stays on its scope.
func TestBtwQuestionsListRefreshesItselfWithAMorphAndKeepsItsScope(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwConversationView{listQuestion("q1", "¿Qué hace?", state.BtwDone, "Hace X")}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, `id="btw-questions-list-s1"`)
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/questions-body?scope=s1"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
	assert.NotContains(t, html, "every 600ms", "no answer is written, so the list does not poll")
}

// The cards of the list share one column that can shrink: a question with no space in it would otherwise widen the column to
// its whole length, and a phone would clip the list. The column is minmax(0,1fr), not the auto of an implicit grid track.
func TestBtwQuestionsListCardsShareAColumnThatCanShrink(t *testing.T) {
	t.Parallel()
	long := "¿" + strings.Repeat("x", 200) + "?"
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwConversationView{listQuestion("q1", long, state.BtwDone, "Hace X")}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, `class="grid grid-cols-[minmax(0,1fr)] content-start gap-2"`)
}

func TestBtwQuestionsListPollsWhileAnAnswerIsWritten(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwConversationView{listQuestion("q1", "¿Qué hace?", state.BtwStreaming, "")}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, "every 600ms", "the card and the count follow the answer being written")
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
}

// Each card opens its answer in a tab of its own, and shows the status of the question in words.
func TestBtwQuestionCardsOpenTheirAnswerInATabAndShowTheirStatus(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwConversationView{
		listQuestion("q1", "¿Uno?", state.BtwStreaming, ""),
		listQuestion("q2", "¿Dos?", state.BtwDone, "Respuesta dos"),
		listQuestion("q3", "¿Tres?", state.BtwFailed, ""),
	}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, `data-dock-path="/tasks/`+editTaskID+`/questions/q2"`)
	assert.Contains(t, html, `data-dock-title="¿Dos?"`)
	assert.Contains(t, html, "Respuesta dos", "the start of the answer is shown on the card")
	assert.Contains(t, html, "Respondiendo")
	assert.Contains(t, html, "Respondida")
	assert.Contains(t, html, "Fallida")
}

func TestBtwQuestionsListSaysWhenThereIsNoQuestionYet(t *testing.T) {
	t.Parallel()

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(state.NewBtwQuestionsView("", editTaskID, nil, true), ""))

	assert.Contains(t, html, "Esta tarea aún no tiene preguntas btw.")
}

// The entry of the actions is a tab link to the list, like the Subagentes entry, with the answers being written.
func TestBtwEntryLinksToTheListAndCountsTheAnswersBeingWritten(t *testing.T) {
	t.Parallel()

	html := renderIn(t, i18n.En, components.BtwEntry("s1", editTaskID, state.BtwListSummary{Offered: true, Answering: 2}))

	assert.Contains(t, html, `data-dock-path="/tasks/`+editTaskID+`/questions"`)
	assert.Contains(t, html, `data-dock-title="btw questions"`)
	assert.Contains(t, html, ">/btw", "the entry has its label")
	assert.Contains(t, html, `role="button"`)
	assert.Contains(t, html, `badge-info">2<`)
}

// A question asked anywhere in the task (the composer or the ask box) tells the entry and the list through the event
// the ask answers with, so an entry rendered before the question shows it without a poll.
func TestBtwEntryRefreshesWhenAQuestionIsAskedAndDoesNotPollWhenIdle(t *testing.T) {
	t.Parallel()

	idle := renderIn(t, i18n.En, components.BtwEntry("s1", editTaskID, state.BtwListSummary{Offered: true}))

	assert.Contains(t, idle, `hx-get="/tasks/`+editTaskID+`/btw-entry?scope=s1"`)
	assert.Contains(t, idle, `hx-trigger="btw-questions-changed from:body, sse:btw-questions`, "a question from another tab refreshes the entry too")
	assert.Contains(t, idle, `hx-swap="morph:outerHTML"`)
	assert.NotContains(t, idle, "every 600ms", "an idle entry does not poll")
}

func TestBtwEntryPollsWhileAnAnswerIsWritten(t *testing.T) {
	t.Parallel()

	writing := renderIn(t, i18n.En, components.BtwEntry("s1", editTaskID, state.BtwListSummary{Offered: true, Answering: 1}))

	assert.Contains(t, writing, `hx-trigger="btw-questions-changed from:body, sse:btw-questions`)
	assert.Contains(t, writing, "every 600ms", "the count follows the answer being written")
	assert.Contains(t, writing, `hx-swap="morph:outerHTML"`)
}

// The list refreshes too when a question is asked, so a question from the composer shows while the list is open.
func TestBtwQuestionsListRefreshesWhenAQuestionIsAsked(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, nil, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, "btw-questions-changed from:body")
}

func TestTaskActionsOffersTheBtwQuestionsEntryWhenItIsOffered(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Scope: "abc123", Task: dto.TaskDTO{ID: "t1"}, BtwList: state.BtwListSummary{Offered: true}}

	body := renderIn(t, i18n.En, components.TaskActions(view))

	assert.Contains(t, body, `data-dock-path="/tasks/t1/questions"`)
}

func TestTaskActionsHidesTheBtwQuestionsEntryWhenItIsNotOffered(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Scope: "abc123", Task: dto.TaskDTO{ID: "t1"}}

	body := renderIn(t, i18n.En, components.TaskActions(view))

	assert.NotContains(t, body, "/questions")
}

// The answer tab shows the question and its answer in the look of the thread, and names the status of the question.
func TestBtwQuestionTabShowsTheQuestionAndItsAnswer(t *testing.T) {
	t.Parallel()
	page := state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: listQuestion("q1", "¿Qué hace?", state.BtwDone, "Hace X"), Found: true}

	html := renderIn(t, i18n.Es, components.BtwQuestionBody(page))

	assert.Contains(t, html, `id="btw-question-body-s1"`)
	assert.Contains(t, html, "¿Qué hace?")
	assert.Contains(t, html, "Hace X")
	assert.Contains(t, html, "Respondida")
	assert.Contains(t, html, `class="btw-q"`, "the question reads as the thread reads it")
	assert.NotContains(t, html, "every 600ms", "an answer that ended does not poll; the window still hears of new turns")
	assert.Contains(t, html, `hx-trigger="btw-questions-changed from:body`, "a follow-up asked elsewhere refreshes the turns")
}

// While the answer streams the tab refreshes with a morph, so the text grows in place and the scroll survives.
func TestBtwQuestionTabRefreshesWithAMorphWhileItsAnswerStreams(t *testing.T) {
	t.Parallel()
	page := state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: listQuestion("q1", "¿Qué hace?", state.BtwStreaming, "Hace"), Found: true}

	html := renderIn(t, i18n.Es, components.BtwQuestionBody(page))

	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/question-body/q1?scope=s1"`)
	assert.Contains(t, html, "every 600ms")
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
	assert.Contains(t, html, `class="btw-caret"`, "the answer carries the caret while it is written")
}

func TestBtwQuestionTabShowsTheReasonOfAFailedAnswer(t *testing.T) {
	t.Parallel()
	question := listQuestion("q1", "¿Qué hace?", state.BtwFailed, "")
	question.Turns[0].Error = "la respuesta se detuvo"

	html := renderIn(t, i18n.Es, components.BtwQuestionBody(state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Conversation: question, Found: true}))

	assert.Contains(t, html, "la respuesta se detuvo")
	assert.Contains(t, html, "Fallida")
}

func TestBtwQuestionTabSaysWhenTheQuestionIsNoLongerInTheTask(t *testing.T) {
	t.Parallel()

	html := renderIn(t, i18n.Es, components.BtwQuestionBody(state.BtwQuestionPage{Scope: "s1", TaskID: editTaskID, Found: false}))

	assert.Contains(t, html, "Esta pregunta ya no está en la lista de la tarea.")
}

// The list tab asks new questions through a box above the list, as the composer's btw mode does: the question goes to
// the fork, the answer is the list again, and the box is cleared when the question is accepted.
func TestBtwQuestionsBodyOffersTheAskBoxWhenTheTaskTakesQuestions(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, nil, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsBody(view))

	assert.Contains(t, html, `data-btw-form`, "accepted questions clear the box, as in the composer")
	assert.Contains(t, html, `data-btw-input`, "Enter asks from the box, as in the composer")
	assert.Contains(t, html, `name="message"`)
	assert.Contains(t, html, `hx-post="/tasks/`+editTaskID+`/questions-ask?scope=s1"`)
	assert.Contains(t, html, `hx-target="#btw-questions-list-s1"`, "the answer replaces the list, not the box")
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, html, ">Preguntar<")
}

// A task that takes no new questions keeps its list, and says why it asks nothing.
func TestBtwQuestionsBodyExplainsThatATaskWithoutBtwAsksNothing(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, nil, false)

	html := renderIn(t, i18n.Es, components.BtwQuestionsBody(view))

	assert.NotContains(t, html, "data-btw-form")
	assert.Contains(t, html, "Las preguntas nuevas se hacen desde una tarea en curso cuyo agente admite btw.")
}

// A refused question is shown inside the list, where the ask answered, so the reader sees why.
func TestBtwQuestionsListShowsTheNoticeOfARefusedQuestion(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, nil, true)

	html := renderIn(t, i18n.En, components.BtwQuestionsList(view, "The question is empty."))

	assert.Contains(t, html, "The question is empty.")
	assert.Contains(t, html, `id="btw-questions-list-s1"`)
}
