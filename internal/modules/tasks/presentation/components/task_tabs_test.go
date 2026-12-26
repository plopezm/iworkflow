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

func TestTaskTabRegionShowsTheFourTabsAndTheActiveBody(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabFiles}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, nil, templ.Raw("<p>cuerpo-visible</p>"), nil, nil, nil))

	assert.Contains(t, html, `id="task-tabs-s1"`)
	assert.Equal(t, 4, strings.Count(html, `role="tab"`))
	for _, label := range []string{">Acciones<", ">Archivos<", ">Cambios<", ">PR / MR<"} {
		assert.Contains(t, html, label)
	}
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/changes?scope=s1"`)
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/code-host?scope=s1"`)
	assert.Contains(t, html, `hx-target="#task-tabs-s1"`)
	assert.Equal(t, 1, strings.Count(html, `aria-selected="true"`), "exactly one tab is selected")
	assert.Contains(t, html, "<p>cuerpo-visible</p>")
}

// Switching the tab morphs the region instead of replacing it, so the kept panes keep their DOM (ui_smoke pins it).
func TestTaskTabRegionSwitchesTabsByMorphingTheRegion(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabActions}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, nil))

	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/files?scope=s1"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, html, `hx-target="#task-tabs-s1"`)
	assert.NotContains(t, html, `hx-swap="outerHTML"`)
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

	assert.Equal(t, 4, strings.Count(html, `role="tab"`))
	assert.NotContains(t, html, ">Jira<")
	assert.NotContains(t, html, `id="task-tabs-s1-jira"`, "no pane is kept for a tab the strip does not show")
}

func TestTaskTabRegionOffersTheJiraTabWithAConnection(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabFiles, JiraVisible: true}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw(""), templ.Raw("<p>archivos</p>"), nil, nil, templ.Raw("<p>panel-jira</p>")))

	assert.Equal(t, 5, strings.Count(html, `role="tab"`))
	assert.Contains(t, html, ">Jira<")
	assert.Contains(t, html, `hx-get="/tasks/`+editTaskID+`/tabs/jira?scope=s1"`)
	assert.Contains(t, paneTag(t, html, "task-tabs-s1-jira"), `class="hidden"`, "the Jira pane is hidden while another tab is active")
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-jira"), "data-keep-pane", "this answer carries the Jira body, so the pane is not kept")
	assert.Contains(t, html, "<p>panel-jira</p>")
	assert.Equal(t, 1, strings.Count(html, `aria-selected="true"`), "exactly one tab is selected")
}

func TestTaskTabRegionShowsTheJiraPaneWhenItIsActive(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabJira, JiraVisible: true}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, templ.Raw("<p>panel-jira</p>")))

	assert.Contains(t, paneTag(t, html, "task-tabs-s1-jira"), `class="stack gap-3 min-h-0 flex-1 overflow-y-auto p-4"`)
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-jira"), "data-keep-pane", "the active Jira pane is carried, not kept")
	assert.Contains(t, html, "<p>panel-jira</p>")
}

// The subagents are not a tab of the strip: they open as a tab of the central dock from the actions.
func TestTaskTabRegionHasNoSubagentsTab(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: "t1", Active: state.TaskTabActions}

	html := renderIn(t, i18n.En, components.TaskTabRegion(tabs, templ.Raw(""), nil, nil, nil, nil))

	assert.NotContains(t, html, "subagents")
	assert.NotContains(t, html, ">Subagents<")
}

// paneTag is the opening tag of the pane with the given id, so a test reads the attributes of one pane.
func paneTag(t *testing.T, html string, id string) string {
	t.Helper()
	start := strings.Index(html, `id="`+id+`"`)
	if !assert.GreaterOrEqual(t, start, 0, "the pane %s is rendered", id) {
		return ""
	}
	end := strings.Index(html[start:], ">")
	if !assert.GreaterOrEqual(t, end, 0, "the pane %s has an opening tag", id) {
		return ""
	}
	return html[start : start+end]
}

// A pane the answer does not carry is marked as kept, so the browser keeps its DOM; the carried pane is not marked. Every
// pane names its task and scope, which is how the browser refuses to keep a pane of another task or scope.
func TestTaskTabRegionMarksThePanesTheAnswerDoesNotCarry(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabChanges}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, nil, nil, templ.Raw("<p>cambios</p>"), nil, nil))

	assert.Contains(t, paneTag(t, html, "task-tabs-s1-actions"), "data-keep-pane")
	assert.Contains(t, paneTag(t, html, "task-tabs-s1-files"), "data-keep-pane")
	assert.Contains(t, paneTag(t, html, "task-tabs-s1-code-host"), "data-keep-pane")
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-changes"), "data-keep-pane", "the carried pane is not kept")
	assert.Equal(t, 4, strings.Count(html, `data-tab-owner="`+editTaskID+`:s1"`), "every pane names its task and scope")
	assert.Contains(t, html, "<p>cambios</p>")
}

// The region still morphs on a tab switch: the carried pane is morphed to its new body and the kept ones are left to the
// browser.
func TestTaskTabRegionKeepsTheJiraPaneOnlyWhenItIsVisible(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabActions, JiraVisible: true}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, templ.Raw("<p>acciones</p>"), nil, nil, nil, nil))

	assert.Contains(t, paneTag(t, html, "task-tabs-s1-jira"), "data-keep-pane")
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-actions"), "data-keep-pane")
}

// The Changes and Jira panes are marked to keep the text typed and the boxes ticked in them across a refresh (task_panes.js),
// so a tab switch does not erase a half-written commit message or an unsent worklog. The other panes are not marked.
func TestTaskTabRegionMarksOnlyTheChangesAndJiraPanesAsKeepingTypedState(t *testing.T) {
	t.Parallel()
	tabs := state.TaskTabs{Scope: "s1", TaskID: editTaskID, Active: state.TaskTabChanges, JiraVisible: true}

	html := renderIn(t, i18n.Es, components.TaskTabRegion(tabs, nil, nil, templ.Raw("<p>cambios</p>"), nil, templ.Raw("<p>jira</p>")))

	assert.Contains(t, paneTag(t, html, "task-tabs-s1-changes"), "data-keep-typed")
	assert.Contains(t, paneTag(t, html, "task-tabs-s1-jira"), "data-keep-typed")
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-files"), "data-keep-typed")
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-code-host"), "data-keep-typed")
	assert.NotContains(t, paneTag(t, html, "task-tabs-s1-actions"), "data-keep-typed")
}
