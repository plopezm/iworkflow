package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/presentation/components"
)

func TestMergeRequestTabOfAMultiProjectTaskHasOneTitledPanelPerProject(t *testing.T) {
	t.Parallel()
	html := render(t, components.TaskMergeRequestProjects(components.TaskMergeRequestProjectsProps{
		TaskID: "t1",
		Projects: []components.TaskMergeRequestProjectProps{
			{Name: "Backend", WorkspaceID: ""},
			{Name: "Frontend", WorkspaceID: "ws-front"},
		},
	}))

	require.Equal(t, 2, strings.Count(html, `data-testid="mr-project"`))
	require.Contains(t, html, `<h3 class="text-base font-semibold text-fg">Backend</h3>`)
	require.Contains(t, html, `<h3 class="text-base font-semibold text-fg">Frontend</h3>`)
	// Only the primary project is badged, and the badge sits in its heading.
	require.Equal(t, 1, strings.Count(html, "Main project"))
	require.Less(t, strings.Index(html, "Main project"), strings.Index(html, ">Frontend<"))
	// The primary project keeps the plain endpoint and id; the extra project targets its workspace.
	require.Contains(t, html, `id="code-host-mr-t1"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/t1/merge-request"`)
	require.Contains(t, html, `id="code-host-mr-t1-ws-front"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/t1/merge-request?workspace=ws-front"`)
	// The primary block comes first, and its panel has no workspace in any of its endpoints.
	primary := html[strings.Index(html, ">Backend<"):strings.Index(html, ">Frontend<")]
	require.NotContains(t, primary, "workspace=")
	require.Contains(t, primary, `hx-get="/code-host/tasks/t1/merge-request"`)
}

// Each project after the first opens with a divider, so the end of one block does not run into the next heading.
func TestMergeRequestTabOfAMultiProjectTaskSeparatesProjectsWithADivider(t *testing.T) {
	t.Parallel()
	html := render(t, components.TaskMergeRequestProjects(components.TaskMergeRequestProjectsProps{
		TaskID: "t1",
		Projects: []components.TaskMergeRequestProjectProps{
			{Name: "Backend"},
			{Name: "Frontend", WorkspaceID: "ws-front"},
			{Name: "Docs", WorkspaceID: "ws-docs"},
		},
	}))

	require.Equal(t, 2, strings.Count(html, `data-testid="mr-project-divider"`), "one divider between each pair of projects")
	require.Equal(t, 2, strings.Count(html, `role="separator"`))
	firstDivider := strings.Index(html, `data-testid="mr-project-divider"`)
	require.Less(t, strings.Index(html, ">Backend<"), firstDivider)
	require.Less(t, firstDivider, strings.Index(html, ">Frontend<"))
	// Only the primary project is badged.
	require.Equal(t, 1, strings.Count(html, "Main project"))
}

// A single project has no wrapper, so it has no divider and no heading badge to add.
func TestMergeRequestTabWithOneProjectHasNoDivider(t *testing.T) {
	t.Parallel()
	html := render(t, components.TaskMergeRequestProjects(components.TaskMergeRequestProjectsProps{
		TaskID:   "t1",
		Projects: []components.TaskMergeRequestProjectProps{{Name: "Backend"}},
	}))

	require.Equal(t, 1, strings.Count(html, `data-testid="mr-project"`))
	require.NotContains(t, html, "mr-project-divider")
	require.NotContains(t, html, `role="separator"`)
}
