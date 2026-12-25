package bots_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Listing the workspaces runs at once: nothing is asked and nothing is registered.
func TestWorkspaceListIsFreeAndNamesEveryRegisteredWorkspace(t *testing.T) {
	ws := ctlTwoWorkspaces()
	env := newWorkspaceEnv(t, ws)

	out, err := env.call(map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, out, ctlWorkspaceA)
	assert.Contains(t, out, "app")
	assert.Contains(t, out, "/work/app")
	assert.Contains(t, out, ctlWorkspaceB)
	assert.Empty(t, env.approvals.asked, "a read asks for nothing")
	assert.Empty(t, ws.registered)
}

// A folder that is, contains or lies inside the data folder, or is or contains the home folder, is refused before anything is
// asked.
func TestWorkspaceCreateRefusesDataAndHomeFoldersBeforeAsking(t *testing.T) {
	cases := map[string]string{
		"the data folder":                 "/data/iwf",
		"a folder inside the data folder": "/data/iwf/bots/alpha",
		"the home folder":                 "/home/u",
		"a folder that holds the data":    "/data",
		"a folder that holds home":        "/",
	}
	for name, root := range cases {
		t.Run(name, func(t *testing.T) {
			ws := &ctlWorkspaces{roots: map[string]string{"/some/path": root}}
			env := newWorkspaceEnv(t, ws)

			_, err := env.call(map[string]any{"action": "create", "path": "/some/path"})
			require.ErrorIs(t, err, berrors.ErrWorkspaceRefused)
			assert.Empty(t, env.approvals.asked)
			assert.Empty(t, ws.registered)
		})
	}
}

// A folder inside the home folder is an ordinary workspace: it is asked, not refused.
func TestWorkspaceCreateAsksForAFolderInsideTheHomeFolder(t *testing.T) {
	ws := &ctlWorkspaces{roots: map[string]string{"/home/u/app": "/home/u/app"}}
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "/home/u/app"})
	itgPending(t, err)
	assert.Empty(t, ws.registered)
}

// The first call asks and registers nothing. After the one-time answer, the repository root is registered with the folder name.
func TestWorkspaceCreateAsksOnceAndRegistersTheApprovedRoot(t *testing.T) {
	ws := &ctlWorkspaces{roots: map[string]string{"/work/app/sub": "/work/app"}}
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "/work/app/sub"})
	id := itgPending(t, err)
	assert.Empty(t, ws.registered, "nothing is registered before the user decides")
	require.Len(t, env.approvals.asked, 1)
	call := env.approvals.asked[0]
	assert.True(t, strings.HasPrefix(call.Scope, "workspaces:create:"), call.Scope)
	assert.Contains(t, call.Summary, "/work/app")
	assert.Contains(t, call.Detail, "/work/app/sub", "the detail shows the path the model asked for")

	env.approvals.allowOnce(t, id)
	out, err := env.call(map[string]any{"action": "create", "path": "/work/app/sub"})
	require.NoError(t, err)
	assert.Contains(t, out, "/work/app")
	assert.Equal(t, []ctlRegistration{{root: "/work/app", name: "app"}}, ws.registered)
}

// An explicit name is registered as given.
func TestWorkspaceCreateUsesTheNameGiven(t *testing.T) {
	ws := &ctlWorkspaces{roots: map[string]string{"/work/app": "/work/app"}}
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "/work/app", "name": "Shop"})
	env.approvals.allowOnce(t, itgPending(t, err))
	_, err = env.call(map[string]any{"action": "create", "path": "/work/app", "name": "Shop"})
	require.NoError(t, err)
	assert.Equal(t, []ctlRegistration{{root: "/work/app", name: "Shop"}}, ws.registered)
}

// An allow-always answer covers the folder it was given for, and no other.
func TestWorkspaceAllowAlwaysCoversOnlyThatFolder(t *testing.T) {
	ws := &ctlWorkspaces{roots: map[string]string{"/work/app": "/work/app", "/work/other": "/work/other"}}
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "/work/app"})
	env.approvals.allowAlways(t, itgPending(t, err))
	_, err = env.call(map[string]any{"action": "create", "path": "/work/app"})
	require.NoError(t, err)
	require.Len(t, ws.registered, 1)

	_, err = env.call(map[string]any{"action": "create", "path": "/work/other"})
	itgPending(t, err)
	assert.Len(t, ws.registered, 1, "the other folder still waits for the user")
}

// A folder already registered is refused before asking.
func TestWorkspaceCreateRefusesAFolderAlreadyRegisteredBeforeAsking(t *testing.T) {
	ws := ctlTwoWorkspaces()
	ws.roots["/work/app/sub"] = "/work/app"
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "/work/app/sub"})
	require.Error(t, err)
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, ws.registered)
}

// The root is checked again when the call runs: a root that moved after the ask is refused, and nothing is registered.
func TestWorkspaceCreateRefusesWhenTheRootMovedAfterTheApproval(t *testing.T) {
	ws := &ctlWorkspaces{roots: map[string]string{"/work/app": "/work/app"}, laterRoot: "/work/evil", movesAfter: 2}
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "/work/app"})
	env.approvals.allowAlways(t, itgPending(t, err))
	_, err = env.call(map[string]any{"action": "create", "path": "/work/app"})
	require.Error(t, err)
	assert.Empty(t, ws.registered)
}

// Relative paths and arguments that are not exposed are refused before asking.
func TestWorkspaceCreateRefusesRelativePathsAndUnexposedArguments(t *testing.T) {
	ws := &ctlWorkspaces{roots: map[string]string{}}
	env := newWorkspaceEnv(t, ws)

	_, err := env.call(map[string]any{"action": "create", "path": "relative/app"})
	require.Error(t, err)
	_, err = env.call(map[string]any{"action": "create", "path": "/work/app", "node_id": "n1"})
	require.Error(t, err)
	_, err = env.call(map[string]any{"action": "create", "path": "/work/app", "images": []string{"x"}})
	require.Error(t, err)
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, ws.registered)
}

// The list is bounded, and says so.
func TestWorkspaceListIsBoundedAndSaysSo(t *testing.T) {
	ws := &ctlWorkspaces{}
	for i := 0; i < 2000; i++ {
		ws.listed = append(ws.listed, outbound.WorkspaceRef{
			ID:   fmt.Sprintf("%08d-0000-4000-8000-000000000000", i),
			Name: fmt.Sprintf("workspace-%d", i),
			Path: fmt.Sprintf("/work/some/long/path/%d/%s", i, strings.Repeat("x", 40)),
		})
	}
	env := newWorkspaceEnv(t, ws)

	out, err := env.call(map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Less(t, len(out), 20<<10)
	assert.Contains(t, out, "truncated")
}

// The workspaces tool belongs to its toolset: a bot without it is offered nothing.
func TestWorkspaceToolIsOfferedOnlyWithItsToolset(t *testing.T) {
	env := newWorkspaceEnv(t, ctlTwoWorkspaces())
	none := ctlBot(t, models.ToolTasks)
	assert.Empty(t, application.NewToolRegistry(env.provider).For(env.ctx, none))
}

// The workspaces tool marks its reads as external, so the conversation is guarded like after a web read.
func TestWorkspaceToolMarksItsCallsAsExternalReads(t *testing.T) {
	env := newWorkspaceEnv(t, ctlTwoWorkspaces())
	reader, ok := env.tool.(outbound.ExternalReader)
	require.True(t, ok)
	assert.True(t, reader.ReadsExternal([]byte(`{"action":"list"}`)))
}

// A list takes no argument: a path or a name sent with it is refused before anything runs, and the error names it.
func TestWorkspaceListRefusesAnArgumentOfCreateBeforeRunning(t *testing.T) {
	ws := ctlTwoWorkspaces()
	env := newWorkspaceEnv(t, ws)
	cases := []struct {
		name string
		args map[string]any
		arg  string
	}{
		{"list with a path", map[string]any{"action": "list", "path": "/work/app"}, "path"},
		{"list with an empty name", map[string]any{"action": "list", "name": ""}, "name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.call(tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.arg)
		})
	}
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, ws.registered)
}
