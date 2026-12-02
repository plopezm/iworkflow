package inbound_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The branch list of an editable project names its select after the project, so the form posts one base branch
// per project. The endpoint is the existing one: only the slot and the field name differ.
func TestProjectBranchesServeTheSelectNamedAfterItsProject(t *testing.T) {
	t.Parallel()
	worktree := lazyWorktree{branches: []models.BranchOption{{Name: "main", Current: true}, {Name: "origin/develop", Remote: true}}}

	html := lazyGet(t, lazyTask(t), worktree, lazyCatalog{}, "/board/tasks/branches?workspace_id=w1&scope=abc123&slot=project")

	assert.Contains(t, html, `id="board-project-branch-w1-abc123"`)
	assert.Contains(t, html, `name="project_base_branch_w1"`)
	assert.Contains(t, html, `<option value="origin/develop"`)
	assert.NotContains(t, html, `name="base_branch"`, "the project select never posts the workspace base_branch")
}

func TestProjectBranchesShowTheFailureInPlaceOfTheSelect(t *testing.T) {
	t.Parallel()

	html := lazyGet(t, lazyTask(t), lazyWorktree{err: errors.New("git broke")}, lazyCatalog{}, "/board/tasks/branches?workspace_id=w1&scope=abc123&slot=project")

	assert.Contains(t, html, "git broke")
	assert.Contains(t, html, `id="board-project-branch-w1-abc123"`, "the slot is replaced, so the list can be asked again")
	assert.NotContains(t, html, `name="project_base_branch_w1"`)
}

// The base branch of a chosen project is labelled with its workspace, so the row reads "Base branch of <name>".
func TestProjectBranchesLabelTheSelectWithItsWorkspaceName(t *testing.T) {
	t.Parallel()
	worktree := lazyWorktree{branches: []models.BranchOption{{Name: "main", Current: true}}}

	html := lazyGet(t, lazyTask(t), worktree, lazyCatalog{}, "/board/tasks/branches?workspace_id=w1&scope=abc123&slot=project")

	assert.Contains(t, html, "Base branch of api")
}

// The primary's select of the create page is labelled with the primary's name too.
func TestCreateBranchesLabelThePrimaryWithItsWorkspaceName(t *testing.T) {
	t.Parallel()
	worktree := lazyWorktree{branches: []models.BranchOption{{Name: "main", Current: true}}}

	html := lazyGet(t, lazyTask(t), worktree, lazyCatalog{}, "/board/tasks/branches?workspace_id=w1&scope=abc123")

	assert.Contains(t, html, "Base branch of api")
}

// Preserve: without the project slot the create page still names its select base_branch, as before.
func TestBranchesWithoutTheProjectSlotStillNameTheBaseBranch(t *testing.T) {
	t.Parallel()
	worktree := lazyWorktree{branches: []models.BranchOption{{Name: "main", Current: true}}}

	html := lazyGet(t, lazyTask(t), worktree, lazyCatalog{}, "/board/tasks/branches?workspace_id=w1&scope=abc123")

	assert.Contains(t, html, `name="base_branch"`)
	assert.NotContains(t, html, "project_base_branch_")
}

// A workspace refresh of the create fields keeps the editable projects checked (they are sent with the refresh).
func TestCreateWorkspacesKeepTheCheckedEditableProjects(t *testing.T) {
	t.Parallel()

	html := lazyGet(t, lazyTask(t), lazyWorktree{}, lazyCatalog{}, "/board/tasks/create-workspaces?scope=abc123&project_id=w1")

	assert.Regexp(t, `name="project_id" value="w1"[^>]*checked`, html, "a project checked before the refresh stays checked")
}
