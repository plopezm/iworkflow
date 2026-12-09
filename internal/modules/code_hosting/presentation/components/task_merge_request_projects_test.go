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
	require.Contains(t, html, `<h3 class="text-sm font-semibold text-fg">Backend</h3>`)
	require.Contains(t, html, `<h3 class="text-sm font-semibold text-fg">Frontend</h3>`)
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
