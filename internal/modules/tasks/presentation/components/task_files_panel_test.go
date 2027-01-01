package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

const filesTaskID = "7d3c2b1a-0000-4000-8000-0000000000aa"

// filesView is a running task shown by one page instance.
func filesView(scope string) state.TaskDetailView {
	return state.TaskDetailView{
		Scope: scope,
		Task:  dto.TaskDTO{ID: filesTaskID, Title: "Tarea", Stage: state.StageWorking},
	}
}

// startTagOf is the opening tag of the element that carries marker; the test fails when there is none.
func startTagOf(t *testing.T, html string, marker string) string {
	t.Helper()
	at := strings.Index(html, marker)
	require.GreaterOrEqual(t, at, 0, "no element carries %s", marker)
	begin := strings.LastIndex(html[:at], "<")
	end := strings.Index(html[at:], ">")
	require.GreaterOrEqual(t, end, 0)
	return html[begin : at+end+1]
}

func TestTaskFilesPanelStartsHiddenUntilAFileOpens(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.TaskFilesPanel(filesView("sc1")))

	tag := startTagOf(t, html, "data-task-files")
	assert.Contains(t, tag, `id="task-files-sc1"`)
	assert.Contains(t, tag, `data-task-id="`+filesTaskID+`"`)
	assert.Contains(t, tag, " hidden", "the panel is shown only when files are open")
}

func TestTaskFilesPanelIdsAreScopedPerTaskInstance(t *testing.T) {
	t.Parallel()
	first := renderIn(t, i18n.En, components.TaskFilesPanel(filesView("sc1")))
	second := renderIn(t, i18n.En, components.TaskFilesPanel(filesView("sc2")))

	assert.Contains(t, first, `id="task-files-sc1"`)
	assert.NotContains(t, first, `id="task-files-sc2"`)
	assert.Contains(t, second, `id="task-files-sc2"`)
	assert.NotContains(t, second, `id="task-files-sc1"`)
}

func TestTaskFilesPanelHasDividerTabBarAndTabTemplate(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.TaskFilesPanel(filesView("sc1")))

	assert.Contains(t, html, "data-task-files-divider")
	assert.Contains(t, html, `role="separator"`)
	assert.Contains(t, html, "dock-divider-row", "the divider reuses the dock styles")
	assert.Contains(t, html, "data-task-files-back")
	assert.Contains(t, html, "data-task-files-tabs")
	assert.Contains(t, html, "data-task-files-bodies")
	assert.Contains(t, html, "<template data-task-files-tab>", "the tab markup is cloned by task_files_panel.js")
	assert.Contains(t, html, "data-task-file-select")
	assert.Contains(t, html, "data-task-file-close")
	assert.Contains(t, html, "data-task-file-dirty", "the dirty marker of an unsaved tab")
	assert.Contains(t, html, "data-confirm-close", "closing a tab with unsaved changes asks first")
}

// A tab whose editor did not load shows the error and a retry button: the panel carries them as a template in the language of
// the request, and task_files_panel.js clones it into the body of the tab.
func TestTaskFilesPanelCarriesTheLoadFailureWithItsRetry(t *testing.T) {
	t.Parallel()
	es := renderIn(t, i18n.Es, components.TaskFilesPanel(filesView("sc1")))
	en := renderIn(t, i18n.En, components.TaskFilesPanel(filesView("sc1")))

	assert.Contains(t, es, "<template data-task-file-error>")
	assert.Contains(t, es, "data-task-file-retry")
	assert.Contains(t, es, "No se pudo cargar el fichero.")
	assert.Contains(t, es, "Reintentar")
	assert.Contains(t, en, "The file could not be loaded.")
	assert.Contains(t, en, "Retry")
}

func TestTaskFilesPanelTextsFollowTheLanguage(t *testing.T) {
	t.Parallel()
	es := renderIn(t, i18n.Es, components.TaskFilesPanel(filesView("sc1")))
	en := renderIn(t, i18n.En, components.TaskFilesPanel(filesView("sc1")))

	assert.Contains(t, es, `aria-label="Volver"`)
	assert.Contains(t, en, `aria-label="Back"`)
	assert.Contains(t, es, "Cambios sin guardar")
	assert.Contains(t, en, "Unsaved changes")
}

func TestTaskFilesReopenButtonIsHiddenUntilFilesAreBackgrounded(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.TaskFilesReopen(filesView("sc1")))

	tag := startTagOf(t, html, "data-task-files-reopen")
	assert.Contains(t, tag, " hidden", "the reopen button shows only on mobile after Back")
	assert.Contains(t, tag, "md:hidden", "the reopen button is a mobile control")
	assert.Contains(t, tag, `data-target="task-files-sc1"`)
}
