package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// listQuestion is one question of the list: a finished one answers its text, a streaming one has none yet.
func listQuestion(id string, text string, status state.BtwStatus, answer string) state.BtwQuestionView {
	return state.BtwQuestionView{
		ID:      id,
		AskedAt: "2026-12-22 10:15",
		Turn:    state.BtwTurnView{Question: text, Answer: answer, Status: status},
	}
}

// The list refreshes itself with a morph, so the reader keeps its focus and scroll, and it stays on its scope.
func TestBtwQuestionsListRefreshesItselfWithAMorphAndKeepsItsScope(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwQuestionView{listQuestion("q1", "¿Qué hace?", state.BtwDone, "Hace X")}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, `id="btw-questions-list-s1"`)
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/questions-body?scope=s1"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
	assert.NotContains(t, html, "every 600ms", "no answer is written, so the list does not poll")
}

func TestBtwQuestionsListPollsWhileAnAnswerIsWritten(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwQuestionView{listQuestion("q1", "¿Qué hace?", state.BtwStreaming, "")}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, "every 600ms", "the card and the count follow the answer being written")
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
}

// Each card opens its answer in a tab of its own, and shows the status of the question in words.
func TestBtwQuestionCardsOpenTheirAnswerInATabAndShowTheirStatus(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwQuestionView{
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
	assert.Contains(t, html, ">btw questions", "the entry has its label")
	assert.Contains(t, html, `role="button"`)
	assert.Contains(t, html, `badge-info">2<`)
}

func TestBtwEntryPollsOnlyWhileAnAnswerIsWritten(t *testing.T) {
	t.Parallel()

	writing := renderIn(t, i18n.En, components.BtwEntry("s1", editTaskID, state.BtwListSummary{Offered: true, Answering: 1}))
	idle := renderIn(t, i18n.En, components.BtwEntry("s1", editTaskID, state.BtwListSummary{Offered: true}))

	assert.Contains(t, writing, `hx-get="/tasks/`+editTaskID+`/btw-entry?scope=s1"`)
	assert.Contains(t, writing, `every 600ms`)
	assert.Contains(t, writing, `hx-swap="morph:outerHTML"`)
	assert.NotContains(t, idle, "hx-get", "an idle entry asks for nothing")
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
