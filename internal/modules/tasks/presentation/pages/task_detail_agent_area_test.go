package pages_test

import (
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// terminalStub stands for the terminal view the composition root injects: it marks the session it was given.
func terminalStub(sessionID string) templ.Component {
	return templ.Raw(`<div data-terminal-session="` + sessionID + `">xterm</div>`)
}

// renderAgentPage renders the detail page of a task with the given agent body, as the handler does for a terminal task.
func renderAgentPage(t *testing.T, view state.TaskDetailView, agent templ.Component) string {
	t.Helper()
	tabs := state.TaskTabs{Scope: "sc1", TaskID: view.Task.ID, Active: state.TaskTabActions}
	return renderIn(t, i18n.Es, pages.TaskDetailPage(
		view,
		tabs,
		templ.Raw("<p>acciones-body</p>"),
		nil,
		nil,
		nil,
		nil,
		agent,
	))
}

func terminalTaskView(sessionID string, starting bool) state.TaskDetailView {
	view := testTaskView(state.StageWorking)
	view.ViewMode = state.ViewModeTerminal
	view.TerminalSessionID = sessionID
	view.TerminalStarting = starting
	view.CanMessage = true
	return view
}

func TestTerminalTaskWithASessionRendersTheTerminalInsteadOfTheChat(t *testing.T) {
	t.Parallel()
	view := terminalTaskView("sess-1", false)

	html := renderAgentPage(t, view, terminalStub("sess-1"))

	assert.Contains(t, html, `data-terminal-session="sess-1"`)
	assert.NotContains(t, html, `id="task-transcript-scroll-sc1"`, "the transcript is not shown")
	assert.NotContains(t, html, `data-composer-input`, "the message box is not shown")
	assert.Contains(t, html, "Mi Tarea", "the header stays")
	assert.Contains(t, html, `id="task-tabs-sc1"`, "the tabs stay")
}

func TestChatTaskRendersTheTranscriptAndTheMessageBox(t *testing.T) {
	t.Parallel()
	view := testTaskView(state.StageWorking)
	view.ViewMode = "chat"

	html := renderAgentPage(t, view, terminalStub("never-shown"))

	assert.Contains(t, html, `id="task-transcript-scroll-sc1"`)
	assert.NotContains(t, html, `data-terminal-session`)
}

func TestTerminalTaskWithoutASessionFallsBackToTheChat(t *testing.T) {
	t.Parallel()
	view := terminalTaskView("", false)

	html := renderAgentPage(t, view, nil)

	assert.Contains(t, html, `id="task-transcript-scroll-sc1"`, "a runtime that runs in chat keeps the chat")
	assert.NotContains(t, html, `data-terminal-session`)
}

func TestTerminalTaskStartingShowsAPlaceholderThatRefreshesItself(t *testing.T) {
	t.Parallel()
	view := terminalTaskView("", true)

	html := renderAgentPage(t, view, nil)

	assert.Contains(t, html, "Iniciando la terminal del agente")
	assert.NotContains(t, html, `id="task-transcript-scroll-sc1"`)
	assert.Contains(t, html, `id="task-agent-area-sc1"`)
	assert.Contains(t, html, `hx-get="/tasks/`+view.Task.ID+`/agent-area?scope=sc1"`)
	assert.Contains(t, html, `hx-trigger="every 1s"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`, "the refresh morphs the area, as AGENTS.md section 3.5 requires")
}

func TestAgentAreaWrapperKeepsItsIdInEveryState(t *testing.T) {
	t.Parallel()
	for name, view := range map[string]state.TaskDetailView{
		"terminal": terminalTaskView("sess-1", false),
		"chat":     testTaskView(state.StageWorking),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var agent templ.Component
			if name == "terminal" {
				agent = terminalStub("sess-1")
			}
			html := renderAgentPage(t, view, agent)
			require.Contains(t, html, `id="task-agent-area-sc1"`)
			assert.NotContains(t, html, `hx-trigger="every`, "only the placeholder refreshes")
		})
	}
}
