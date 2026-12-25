package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// A question that failed after it started answering (a stopped answer keeps its partial text) shows why it failed, not
// the partial answer alone.
func TestBtwQuestionCardShowsTheReasonOfAFailedQuestionEvenWhenItHoldsAPartialAnswer(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, []state.BtwConversationView{{
		ID:      "q1",
		AskedAt: "2026-12-22 10:15",
		Turns:   []state.BtwTurnView{{Question: "¿Uno?", Answer: "Empezó a responder", Status: state.BtwFailed, Error: "Motivo del fallo"}},
	}}, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, "Fallida")
	assert.Contains(t, html, "Motivo del fallo", "the failure reason is the line of a failed card")
}

// A question asked from another browser tab reaches an open list through the task stream: the list and the entry listen to
// the btw event of the task, which the page stream sends on its own (no activity notice).
func TestBtwQuestionsListRefreshesWhenAnotherTabAsksAQuestion(t *testing.T) {
	t.Parallel()
	view := state.NewBtwQuestionsView("s1", editTaskID, nil, true)

	html := renderIn(t, i18n.Es, components.BtwQuestionsList(view, ""))

	assert.Contains(t, html, "sse:btw-questions")
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`, "the list refreshes with a morph, as AGENTS.md 3.5 requires")
}

func TestBtwEntryRefreshesWhenAnotherTabAsksAQuestion(t *testing.T) {
	t.Parallel()

	html := renderIn(t, i18n.En, components.BtwEntry("s1", editTaskID, state.BtwListSummary{Offered: true}))

	assert.Contains(t, html, "sse:btw-questions")
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
}
