package components_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/code_hosting/presentation/components"
)

func TestPanelOfAProjectLoadsAndTargetsItsOwnEndpointAndId(t *testing.T) {
	t.Parallel()
	html := render(t, components.TaskMergeRequestPanel(components.TaskMergeRequestPanelProps{TaskID: "t1", WorkspaceID: "ws-web"}))

	require.Contains(t, html, `id="code-host-mr-t1-ws-web"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/t1/merge-request?workspace=ws-web"`)
}

func TestPanelOfThePrimaryProjectKeepsItsPlainEndpointAndId(t *testing.T) {
	t.Parallel()
	html := render(t, components.TaskMergeRequestPanel(components.TaskMergeRequestPanelProps{TaskID: "t1"}))

	require.Contains(t, html, `id="code-host-mr-t1"`)
	require.Contains(t, html, `hx-get="/code-host/tasks/t1/merge-request"`)
	require.NotContains(t, html, "workspace=")
}

func TestPathsCarryTheProjectOnlyWhenThereIsOne(t *testing.T) {
	t.Parallel()
	require.Equal(t, "/code-host/tasks/t1/merge?workspace=ws", components.MergePath("t1", "ws"))
	require.Equal(t, "/code-host/tasks/t1/merge", components.MergePath("t1", ""))
	require.Equal(t, "/code-host/tasks/t1/push?workspace=ws", components.PushPath("t1", "ws"))
	require.Equal(t, "/code-host/tasks/t1/merge-request?confirm=1&workspace=ws", components.MergeRequestConfirmPath("t1", "ws"))
	require.Equal(t, "/code-host/tasks/t1/merge-request?confirm=1", components.MergeRequestConfirmPath("t1", ""))
}
