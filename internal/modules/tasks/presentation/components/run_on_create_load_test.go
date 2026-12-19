package components_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The create page with a stored irelay node and a preselected workspace: the notice asks for its state on load, and
// that request must name the workspace. The workspace select is lazily loaded, so until it arrives the hidden input
// of the placeholder stands for it; the notice's include target has to resolve to that input.
func TestCreatePageNoticeFirstLoadNamesThePreselectedWorkspace(t *testing.T) {
	t.Parallel()
	form := state.CreateForm{
		Scope:         "s1",
		WorkspaceID:   "ws1",
		BaseBranch:    "dev",
		DefaultBranch: "main",
		Node:          "node-ana",
		Nodes:         []state.NodeChoice{{ID: "node-ana", Name: "Ana"}},
	}
	body := renderRelatedIn(t, i18n.En, components.CreateTaskFields(form))

	notice := regexp.MustCompile(`<div[^>]*id="board-run-on-notice-s1"[^>]*>`).FindString(body)
	require.NotEmpty(t, notice, "the notice renders under the run-on selector")
	assert.Contains(t, notice, `hx-include="#board-run-on-s1, #board-workspace-select-s1"`)
	assert.Contains(t, notice, `hx-trigger="load, `, "the first load asks for the state")

	target := regexp.MustCompile(`<input[^>]*id="board-workspace-select-s1"[^>]*/?>`).FindString(body)
	require.NotEmpty(t, target, "before the workspace select loads, the placeholder carries the include target's id")
	assert.Contains(t, target, `type="hidden"`)
	assert.Contains(t, target, `name="workspace_id"`)
	assert.Contains(t, target, `value="ws1"`, "the first-load request sends the preselected workspace")
}

// The workspace fields refresh with the workspace the form names. Their hx-include spells the workspace field by its literal
// name, because a templ expression would HTML-escape the quotes; this pins those exact bytes and the name they carry.
func TestWorkspaceFieldsIncludeSpellsTheWorkspaceFieldName(t *testing.T) {
	t.Parallel()
	form := state.CreateForm{Scope: "s1", WorkspaceID: "ws1", BaseBranch: "dev", DefaultBranch: "main"}
	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(form))

	want := `hx-include="find [name='` + state.WorkspaceField + `'], find [name='base_branch'], find [name='related_project_id'], find [name='project_id'], find [name^='project_base_branch_']"`
	assert.Contains(t, body, want)
}

// Without a stored node the notice makes no request on load and no lazy input stands in for the select's id twice.
func TestCreatePageThisPCAsksNothingOnLoad(t *testing.T) {
	t.Parallel()
	form := state.CreateForm{Scope: "s1", WorkspaceID: "ws1", BaseBranch: "dev", DefaultBranch: "main", Nodes: []state.NodeChoice{{ID: "node-ana", Name: "Ana"}}}
	body := renderRelatedIn(t, i18n.En, components.CreateTaskFields(form))

	notice := regexp.MustCompile(`<div[^>]*id="board-run-on-notice-s1"[^>]*>`).FindString(body)
	require.NotEmpty(t, notice)
	assert.NotContains(t, notice, `hx-trigger="load`)
	assert.NotContains(t, body, "cannot push")

	// Exactly one element carries the workspace select's id: the lazy placeholder while the workspaces load.
	selectID := `id="` + state.Scoped(state.WorkspaceSelectSlot, "s1") + `"`
	assert.Equal(t, 1, strings.Count(body, selectID), "one element carries the workspace select id on the create page")
}
