package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/workspaces/presentation/state"
)

func TestRegisterFormBaseBranchSlotMorphsItsContentAndListensForThePath(t *testing.T) {
	body := render(t, WorkspaceRegister(state.RegisterForm{BaseBranch: "develop"}))

	assert.Contains(t, body, `id="workspace-base-branch"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `hx-get="/workspaces/branches"`)
	assert.Contains(t, body, "htmx:oobAfterSwap", "the folder picker fills the path out of band")
	assert.Contains(t, body, `name="base_branch"`)
	assert.Contains(t, body, `value="develop"`, "before the branches arrive the field keeps the typed branch")
}

func TestBaseBranchContentRefreshingAsksForTheFetchedListOnce(t *testing.T) {
	body := render(t, BaseBranchContent(state.BaseBranchField{Branches: []string{"main", "origin/develop"}, Selected: "origin/develop", Refreshing: true}))

	assert.Contains(t, body, `<option value="origin/develop" selected`)
	assert.Contains(t, body, `hx-get="/workspaces/branches?refresh=1"`)
	assert.Contains(t, body, `hx-trigger="load"`)
	assert.Contains(t, body, "data-keep-selection", "a pick made while the fetch runs survives the refreshed list")
}
