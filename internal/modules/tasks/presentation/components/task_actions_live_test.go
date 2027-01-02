package components_test

import (
	"html"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The actions of a terminal task refresh with the page stream and morph their content, so an idle task offers its
// finish and its new session without a reload.
func TestTaskActionsBodyOfATerminalTaskRefreshesItselfWithMorph(t *testing.T) {
	t.Parallel()
	view := taskActionsView("t1", false, false)
	view.ViewMode = state.ViewModeTerminal

	body := renderIn(t, i18n.En, components.TaskActionsBody(view))

	assert.Contains(t, body, `id="task-actions-abc123"`)
	assert.Contains(t, body, `hx-get="/tasks/t1/actions?scope=abc123"`)
	assert.Contains(t, body, `hx-trigger="`+html.EscapeString("load, "+state.ActivityTrigger("t1"))+`"`, "the actions ask for their state when processed, then on each event")
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`, "the refresh morphs the content, as AGENTS.md section 3.5 requires")
	assert.Contains(t, body, `hx-sync="this:replace"`)
}

// The refresh of the actions keeps the panels the user opened (the finish preview, the subagents dialog, unsaved related
// projects). The morph hook only acts inside the region that refreshes, so the region carries a marker, and only a
// terminal task has one.
func TestTaskActionsBodyOfATerminalTaskMarksItsLiveRegion(t *testing.T) {
	t.Parallel()
	view := taskActionsView("t1", false, false)
	view.ViewMode = state.ViewModeTerminal

	body := renderIn(t, i18n.En, components.TaskActionsBody(view))

	assert.Contains(t, body, `data-live-refresh`, "the morph hook keeps open panels only inside this region")
}

// A chat task refreshes its actions the same way: an agent started from the Iniciar button of the page offers its
// Finalizar on the page without a reload. The region keeps the panels and the unsaved choices the user has open.
func TestTaskActionsBodyOfAChatTaskRefreshesItselfWithMorph(t *testing.T) {
	t.Parallel()
	view := taskActionsView("t1", false, false)

	body := renderIn(t, i18n.En, components.TaskActionsBody(view))

	assert.Contains(t, body, `id="task-actions-abc123"`)
	assert.Contains(t, body, `hx-get="/tasks/t1/actions?scope=abc123"`)
	assert.Contains(t, body, `hx-trigger="`+html.EscapeString("load, "+state.ActivityTrigger("t1"))+`"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`, "the refresh morphs the content, as AGENTS.md section 3.5 requires")
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `data-live-refresh`, "the morph hook keeps open panels inside a chat task too")
}
