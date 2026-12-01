package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// projectRow is the opening tag of the row of one workspace in the editable projects list.
func projectRow(t *testing.T, body string, workspaceID string) string {
	t.Helper()
	start := strings.Index(body, `data-project-row data-workspace-id="`+workspaceID+`"`)
	require.GreaterOrEqual(t, start, 0, "the row of %s is rendered", workspaceID)
	return body[start : start+strings.Index(body[start:], ">")]
}

// projectInput is the opening tag of the checkbox of one workspace in the editable projects list.
func projectInput(t *testing.T, body string, workspaceID string) string {
	t.Helper()
	start := strings.Index(body, `name="project_id" value="`+workspaceID+`"`)
	require.GreaterOrEqual(t, start, 0, "the checkbox of %s is rendered", workspaceID)
	open := strings.LastIndex(body[:start], "<input")
	return body[open : start+strings.Index(body[start:], ">")]
}

func TestProjectsFieldRendersOneCheckboxPerWorkspaceNamedProjectId(t *testing.T) {
	t.Parallel()
	projects := []state.ProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api", DefaultBranch: "main"}}

	body := renderRelatedIn(t, i18n.En, components.ProjectsField("s1", projects))

	assert.Contains(t, body, `data-editable-projects`)
	assert.Contains(t, body, `<span class="text-sm font-medium text-fg">Additional projects</span>`)
	input := projectInput(t, body, "api-id")
	assert.Contains(t, input, `name="project_id"`)
	assert.Contains(t, input, `value="api-id"`)
	assert.NotContains(t, input, "checked", "an unchosen project is not checked")
}

func TestProjectsFieldHidesThePrimaryRowAndNeverChecksIt(t *testing.T) {
	t.Parallel()
	projects := []state.ProjectChoice{
		{ID: "own-id", Name: "own", Path: "/repos/own", Primary: true, Selected: false},
		{ID: "api-id", Name: "api", Path: "/repos/api"},
	}

	body := renderRelatedIn(t, i18n.En, components.ProjectsField("s1", projects))

	assert.Contains(t, projectRow(t, body, "own-id"), "hidden", "the primary is the task's workspace, not an editable project")
	assert.NotContains(t, projectRow(t, body, "api-id"), "hidden")
	assert.NotContains(t, projectInput(t, body, "own-id"), "checked")
}

func TestProjectsFieldChecksTheChosenProjects(t *testing.T) {
	t.Parallel()
	projects := []state.ProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api", Selected: true}}

	body := renderRelatedIn(t, i18n.En, components.ProjectsField("s1", projects))

	assert.Contains(t, projectInput(t, body, "api-id"), "checked")
}

func TestProjectsFieldGivesEachProjectItsBaseBranchSlotLoadedFromTheBranchesEndpoint(t *testing.T) {
	t.Parallel()
	projects := []state.ProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api"}}

	body := renderRelatedIn(t, i18n.En, components.ProjectsField("s1", projects))

	assert.Contains(t, body, `data-project-branch-src="/board/tasks/branches?`)
	assert.Contains(t, body, "slot=project")
	assert.Contains(t, body, "workspace_id=api-id")
	assert.Contains(t, body, "scope=s1")
	assert.Contains(t, body, `data-project-branch-slot`, "the select is loaded into this slot when the project is checked")
}

func TestProjectsFieldRendersNothingWithoutWorkspaces(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.ProjectsField("s1", nil))

	assert.NotContains(t, body, "data-editable-projects")
	assert.NotContains(t, body, `name="project_id"`)
}

func TestProjectsFieldIsLocalised(t *testing.T) {
	t.Parallel()
	projects := []state.ProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api"}}

	body := renderRelatedIn(t, i18n.Es, components.ProjectsField("s1", projects))

	assert.Contains(t, body, "Proyectos adicionales")
}

func TestBranchSelectFieldNamesTheSelectAsGiven(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.BranchSelectField(
		"board-project-branch-api-id-s1", dto.ProjectBaseBranchPrefix+"api-id", state.BranchChoices(nil, ""), "", "main"))

	assert.Contains(t, body, `name="project_base_branch_api-id"`)
	assert.NotContains(t, body, `name="base_branch"`)
	assert.Contains(t, body, `id="board-project-branch-api-id-s1"`)
}

func TestCreateFieldsPlaceTheEditableProjectsAfterTheRelatedProjects(t *testing.T) {
	t.Parallel()
	form := state.CreateForm{
		Scope:           "s1",
		WorkspaceID:     "own-id",
		Workspaces:      []dto.WorkspaceOptionDTO{{ID: "own-id", Name: "app"}, {ID: "api-id", Name: "api", Path: "/repos/api"}},
		RelatedProjects: []state.RelatedProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api"}},
		Projects:        []state.ProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api", Selected: true}},
	}

	// The workspace fields are the ones that carry the lists: the create page loads them in the background.
	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(form))

	related := strings.Index(body, `data-related-projects`)
	editable := strings.Index(body, `data-editable-projects`)
	require.True(t, related >= 0 && editable >= 0)
	assert.Less(t, related, editable, "the editable list comes after the related one")
	assert.Contains(t, projectInput(t, body, "api-id"), "checked")
	assert.Contains(t, body, `hx-include="find [name='workspace_id'], find [name='base_branch'], find [name='related_project_id'], find [name='project_id'], find [name^='project_base_branch_']"`,
		"a workspace refresh keeps the checked editable projects and their branches")
}

// Rule: the edit page of a backlog task has no editable projects (S7): a project cannot change after creation.
func TestEditFieldsDoNotRenderTheEditableProjects(t *testing.T) {
	t.Parallel()
	form := state.EditForm{
		Scope:           "s1",
		TaskID:          "t1",
		WorkspaceID:     "own-id",
		RelatedProjects: []state.RelatedProjectChoice{{ID: "api-id", Name: "api", Path: "/repos/api"}},
	}

	body := renderRelatedIn(t, i18n.En, components.TaskEditFields(form))

	assert.NotContains(t, body, "data-editable-projects")
	assert.NotContains(t, body, `name="project_id"`)
	assert.NotContains(t, body, `project_base_branch_`)
}

// hxInclude is the value of the hx-include attribute of the first element that carries one in the body.
func hxInclude(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `hx-include="`)
	require.GreaterOrEqual(t, start, 0, "the refresh of the workspace fields has an hx-include")
	start += len(`hx-include="`)
	return body[start : start+strings.Index(body[start:], `"`)]
}

func TestWorkspaceFieldsRefreshSendsTheBaseBranchOfEachEditableProject(t *testing.T) {
	t.Parallel()

	body := renderRelatedIn(t, i18n.En, components.WorkspaceFields(state.CreateForm{Scope: "s1", WorkspaceID: "own-id"}))

	// A picked per-project branch travels with the refresh, so the morph does not reset it to the workspace branch.
	assert.Contains(t, hxInclude(t, body), "project_base_branch_", "the refresh includes the per-project base branch selects")
	assert.Contains(t, hxInclude(t, body), "project_id", "the refresh keeps sending the checked projects")
}
