package pages_test

import (
	"html"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// A terminal task refreshes its status badge with the page stream, as the transcript of a chat does: the same activity
// trigger, and a morph of the content so the element stays in the page. The actions are covered by the components.
func TestTerminalTaskRefreshesItsStatusWithTheStreamAndMorph(t *testing.T) {
	t.Parallel()
	view := terminalTaskView("sess-1", false)

	page := renderAgentPage(t, view, terminalStub("sess-1"))

	id := view.Task.ID
	assert.Contains(t, page, `id="task-status-sc1"`)
	assert.Contains(t, page, `hx-get="/tasks/`+id+`/status?scope=sc1"`)
	assert.Contains(t, page, `hx-trigger="`+html.EscapeString("load, "+state.ActivityTrigger(id))+`"`, "the badge asks for its state when processed, then on each event")
	// The search window of the page has one morph of its own: its query asks the results when typed (a user action, not a refresh).
	assert.Equal(t, 2, strings.Count(page, `hx-swap="morph:innerHTML"`), "the badge morphs its content; the search query morphs its results")
	assert.Equal(t, 1, strings.Count(page, `hx-sync="this:replace"`), "the badge replaces its own request; the search query queues its newest one")
	assert.Contains(t, page, `data-terminal-session="sess-1"`, "the terminal is not re-rendered by the refresh")
}

// A chat task keeps its status static, as before: its transcript is the part that refreshes.
func TestChatTaskKeepsItsStatusStatic(t *testing.T) {
	t.Parallel()
	view := testTaskView(state.StageWorking)
	view.ViewMode = "chat"

	page := renderAgentPage(t, view, nil)

	assert.NotContains(t, page, `/status?scope=`)
	// The search window's query is the only other morph: it is typed by the user, never refreshed by the page.
	assert.Equal(t, 2, strings.Count(page, `hx-swap="morph:innerHTML"`), "only the transcript morphs on refresh; the search query morphs when typed")
}
