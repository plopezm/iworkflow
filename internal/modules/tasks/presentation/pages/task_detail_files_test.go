package pages_test

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The file panel sits between the agent area and the task panel of a running task: it takes the place of the task panel
// while files are open (the task panel is the next sibling, which the stylesheet hides).
func TestTaskDetailPageRendersTheFilePanelBeforeTheTaskPanelWhenRunning(t *testing.T) {
	t.Parallel()
	view := testTaskView(state.StageWorking)
	tabs := state.TaskTabs{Scope: "sc1", TaskID: view.Task.ID, Active: state.TaskTabActions}

	html := renderIn(t, i18n.Es, pages.TaskDetailPage(view, tabs, templ.Raw("<p>acciones-body</p>"), nil, nil, nil, nil, nil))

	files := strings.Index(html, `id="task-files-sc1"`)
	collapse := strings.Index(html, "data-collapse-root")
	require.GreaterOrEqual(t, files, 0, "the running task has its file panel")
	require.Greater(t, collapse, files, "the file panel comes before the task panel")
	assert.Contains(t, html, "data-task-files-reopen", "the mobile reopen button is in the header")
}

func TestTaskDetailPageInBacklogHasNoFilePanel(t *testing.T) {
	t.Parallel()
	view := testTaskView(state.StageBacklog)
	tabs := state.TaskTabs{Scope: "sc1", TaskID: view.Task.ID, Active: state.TaskTabActions}

	html := renderIn(t, i18n.Es, pages.TaskDetailPage(view, tabs, templ.Raw("<p>acciones-body</p>"), nil, nil, nil, nil, nil))

	assert.NotContains(t, html, "data-task-files")
	assert.NotContains(t, html, "data-task-files-reopen")
}
