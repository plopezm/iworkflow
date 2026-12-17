package components_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// projectTabsView is the diff view of a task with the given repositories, shown in the layout of project.
func projectTabsView(project string, projects ...state.DiffProject) state.DiffView {
	view := state.NewDiffView("sc1", "task-1", dto.TaskDiffDTO{Patch: viewPatch}, state.DefaultDiffLayout().WithProject(project))
	view.Projects = projects
	return view
}

var twoProjects = []state.DiffProject{{WorkspaceID: "ws-1", Label: "demo"}, {WorkspaceID: "ws-api", Label: "api"}}

// tabAnchorPattern reads one project tab: its address, its classes and its label.
var tabAnchorPattern = regexp.MustCompile(`<a class="([^"]*)" href="([^"]*)"[^>]*>([^<]*)</a>`)

// Tabs appear only for a task with more than one repository; a single-project view has none.
func TestDiffProjectTabsAppearOnlyForMultiProjectTasks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		projects []state.DiffProject
		want     []string
	}{
		{name: "no repositories listed", projects: nil, want: nil},
		{name: "one repository is single-project", projects: []state.DiffProject{{WorkspaceID: "ws-1", Label: "demo"}}, want: nil},
		{name: "two repositories get one tab each", projects: twoProjects, want: []string{"demo", "api"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			html := renderIn(t, i18n.En, components.DiffView(projectTabsView("", tt.projects...)))

			var labels []string
			for _, match := range tabAnchorPattern.FindAllStringSubmatch(html, -1) {
				if strings.Contains(match[2], "project=") {
					labels = append(labels, match[3])
				}
			}
			assert.Equal(t, tt.want, labels)
			assert.Equal(t, len(tt.want) > 0, strings.Contains(html, `class="diff-segmented diff-projects"`))
		})
	}
}

// Each tab is an htmx link that reloads the panel with the project of the tab; the one in use is marked.
func TestDiffProjectTabsLinkToTheirProjectAndMarkTheActiveOne(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		project    string
		wantActive string
	}{
		{name: "empty project marks the primary repository", project: "", wantActive: "demo"},
		{name: "primary project marks the primary repository", project: "ws-1", wantActive: "demo"},
		{name: "extra project marks its repository", project: "ws-api", wantActive: "api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			html := renderIn(t, i18n.En, components.DiffView(projectTabsView(tt.project, twoProjects...)))

			for _, match := range tabAnchorPattern.FindAllStringSubmatch(html, -1) {
				if !strings.Contains(match[2], "project=") {
					continue
				}
				active := strings.Contains(match[1], "diff-segment-active")
				assert.Equal(t, match[3] == tt.wantActive, active, "tab %s", match[3])
				assert.Contains(t, html, `hx-get="`+match[2]+`"`)
			}
			assert.Contains(t, html, `project=ws-api`)
		})
	}
}

// Tabs are not refreshed by themselves: they carry no trigger, so they only swap when clicked.
func TestDiffProjectTabsAreNotAutoRefreshed(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.DiffView(projectTabsView("", twoProjects...)))

	require.Contains(t, html, `class="diff-segmented diff-projects"`)
	block := html[strings.Index(html, `class="diff-segmented diff-projects"`):]
	block = block[:strings.Index(block, "</div>")]
	assert.NotContains(t, block, "hx-trigger")
	assert.NotContains(t, block, `hx-swap="morph`)
}

// A single-project view keeps every address free of the project parameter.
func TestSingleProjectViewAddressesCarryNoProject(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.DiffView(projectTabsView("")))

	assert.NotContains(t, html, "project=")
	assert.NotContains(t, html, "diff-projects")
}

// Each tab shows a loading line.
func TestDiffProjectTabsShowLoadingWhileFetching(t *testing.T) {
	t.Parallel()
	html := renderIn(t, i18n.En, components.DiffView(projectTabsView("ws-1", twoProjects...)))
	assert.Contains(t, html, `id="`+state.DiffViewRegionID("sc1")+`-loading"`)
	assert.Contains(t, html, `class="diff-project-loading"`)
	assert.Equal(t, 2, strings.Count(html, `hx-indicator="#`+state.DiffViewRegionID("sc1")+`-loading"`))
}
