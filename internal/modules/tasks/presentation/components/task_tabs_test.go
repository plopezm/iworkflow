package components_test

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestTaskTabRegionShowsTheFiveTabsAndTheActiveBody(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabFiles}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, nil, templ.Raw("<p>cuerpo-visible</p>"), nil, nil, nil))

	assert.Contains(t, html, `id="task-tabs-s1"`)
	assert.Equal(t, 5, strings.Count(html, `role="tab"`))
	for _, label := range []string{">Acciones<", ">Archivos<", ">Cambios<", ">PR / MR<", ">Subagentes<"} {
		assert.Contains(t, html, label)
	}
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/changes?scope=s1"`)
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/code-host?scope=s1"`)
	assert.Contains(t, html, `hx-target="#task-tabs-s1"`)
	assert.Equal(t, 1, strings.Count(html, `aria-selected="true"`), "exactly one tab is selected")
	assert.Contains(t, html, "<p>cuerpo-visible</p>")
}

func TestTaskTabRegionNamesTheActionsTabInEnglish(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{TaskID: editTaskID, Active: state.TaskTabActions}

	html := renderIn(t, i18n.En, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, nil))

	assert.Contains(t, html, ">Actions<")
	assert.Contains(t, html, ">Files<")
	assert.Contains(t, html, ">Changes<")
	assert.Contains(t, html, ">PR / MR<")
}

func TestTaskTabRegionHidesTheJiraTabWithoutAConnection(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabActions, JiraVisible: false}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, nil))

	assert.Equal(t, 5, strings.Count(html, `role="tab"`))
	assert.NotContains(t, html, ">Jira<")
	assert.NotContains(t, html, `id="task-tabs-s1-jira"`, "no pane is kept for a tab the strip does not show")
}

func TestTaskTabRegionOffersTheJiraTabWithAConnection(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabFiles, JiraVisible: true}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw(""), templ.Raw("<p>archivos</p>"), nil, nil, templ.Raw("<p>panel-jira</p>")))

	assert.Equal(t, 6, strings.Count(html, `role="tab"`))
	assert.Contains(t, html, ">Jira<")
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/jira?scope=s1"`)
	assert.Contains(t, html, `id="task-tabs-s1-jira" class="hidden"`, "the Jira pane is kept, hidden while another tab is active")
	assert.Contains(t, html, "<p>panel-jira</p>")
	assert.Equal(t, 1, strings.Count(html, `aria-selected="true"`), "exactly one tab is selected")
}

func TestTaskTabRegionShowsTheJiraPaneWhenItIsActive(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabJira, JiraVisible: true}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, templ.Raw("<p>panel-jira</p>")))

	assert.Contains(t, html, `id="task-tabs-s1-jira" class="stack gap-3 min-h-0 flex-1 overflow-y-auto p-4"`)
	assert.Contains(t, html, "<p>panel-jira</p>")
}

// The Subagents tab loads the team view when it opens, from the address that also refreshes it, and its label counts the
// subagents still working.
func TestTaskTabRegionLoadsTheTeamViewOnTheSubagentsTab(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: "t1", Active: state.TaskTabSubagents, SubagentsActive: 2}

	html := renderIn(t, i18n.En, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, nil))

	assert.Contains(t, html, `hx-get="/tasks/t1/subagents?body=1&amp;scope=s1"`)
	assert.Contains(t, html, `hx-trigger="load"`)
	assert.Contains(t, html, `id="task-tabs-s1-subagents"`)
	assert.Contains(t, html, `badge-info">2<`, "two subagents are still working")
}

func TestTaskTabRegionShowsNoSubagentsCountWhenNoneIsWorking(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: "t1", Active: state.TaskTabActions}

	html := renderIn(t, i18n.En, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, nil))

	assert.Contains(t, html, `hx-get="/tasks/t1/tabs/subagents?scope=s1"`, "the tab is always in the strip")
	assert.NotContains(t, html, "badge-info")
	assert.NotContains(t, html, `hx-trigger="load"`, "the team view is only loaded by its own tab")
}
