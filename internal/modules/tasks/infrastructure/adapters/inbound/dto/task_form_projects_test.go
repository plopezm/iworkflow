package dto

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// projectsRequest posts a url-encoded create form (no images) with the given fields.
func projectsRequest(fields url.Values) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/board/tasks", strings.NewReader(fields.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

func TestParseTaskFormReadsEveryEditableProjectInOrderWithItsBaseBranch(t *testing.T) {
	t.Parallel()
	first, second := uuid.NewString(), uuid.NewString()
	fields := url.Values{
		"project_id":                    {first, second},
		ProjectBaseBranchPrefix + first: {"  origin/develop  "},
	}

	form, err := ParseTaskForm(httptest.NewRecorder(), projectsRequest(fields))

	require.NoError(t, err)
	assert.Equal(t, []string{first, second}, form.ProjectIDs)
	assert.Equal(t, "origin/develop", form.ProjectBaseBranches[first], "the branch is read by the id it belongs to, trimmed")
	assert.Empty(t, form.ProjectBaseBranches[second], "a project without a branch chooses the workspace branch")
}

func TestToNewTaskMapsEachEditableProjectWithItsBaseBranch(t *testing.T) {
	t.Parallel()
	project := uuid.NewString()
	tests := map[string]struct {
		branch     string
		wantBranch string
		wantErr    bool
	}{
		"blank branch means the workspace branch": {branch: "", wantBranch: ""},
		"remote branch is kept":                   {branch: "origin/develop", wantBranch: "origin/develop"},
		"option-like branch is refused":           {branch: "-x", wantErr: true},
		"branch over the limit is refused":        {branch: strings.Repeat("a", MaxBaseBranchLength+1), wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			form := validForm()
			form.ProjectIDs = []string{project}
			form.ProjectBaseBranches = map[string]string{project: tt.branch}

			input, _, err := form.ToNewTask()

			if tt.wantErr {
				var formErr *FormError
				require.True(t, errors.As(err, &formErr), "a bad branch is a form error, as base_branch is")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []models.TaskProject{{WorkspaceID: project, BaseBranch: tt.wantBranch}}, input.Projects)
		})
	}
}

func TestToNewTaskHasNoEditableProjectsWhenNoneIsChosen(t *testing.T) {
	t.Parallel()
	input, _, err := validForm().ToNewTask()

	require.NoError(t, err)
	assert.Empty(t, input.Projects)
}

func TestToNewTaskDropsThePrimaryProjectWithoutRefusingItsBranch(t *testing.T) {
	t.Parallel()
	own, other := uuid.NewString(), uuid.NewString()
	form := validForm()
	form.WorkspaceID = own
	form.ProjectIDs = []string{own, other}
	form.ProjectBaseBranches = map[string]string{own: "-x", other: ""}

	input, _, err := form.ToNewTask()

	require.NoError(t, err, "the primary is the task's workspace: its row never reaches the list, so its branch is not read")
	assert.Equal(t, []models.TaskProject{{WorkspaceID: other}}, input.Projects)
}

func TestToNewTaskKeepsAnInvalidProjectIdForTheDomainToRefuse(t *testing.T) {
	t.Parallel()
	valid := uuid.NewString()
	form := validForm()
	form.ProjectIDs = []string{valid, "no-es-uuid"}

	input, _, err := form.ToNewTask()

	require.NoError(t, err, "the form layer keeps the ids; the domain owns their rule")
	_, err = input.Validated()
	assert.ErrorIs(t, err, werrors.InvalidTaskProject("no-es-uuid"))
}

func TestAnIdInBothProjectListsEndsOnlyAsAnEditableProject(t *testing.T) {
	t.Parallel()
	shared, related := uuid.NewString(), uuid.NewString()
	form := validForm()
	form.ProjectIDs = []string{shared}
	form.RelatedProjectIDs = []string{shared, related}

	input, _, err := form.ToNewTask()
	require.NoError(t, err)
	validated, err := input.Validated()
	require.NoError(t, err)

	assert.Equal(t, []models.TaskProject{{WorkspaceID: shared}}, validated.Projects)
	assert.Equal(t, []string{related}, validated.RelatedProjectIDs, "a project is one or the other")
}

// A repeated project_id (the browser sent the workspace twice) is one editable project, first occurrence wins.
func TestToNewTaskDeduplicatesRepeatedEditableProjects(t *testing.T) {
	t.Parallel()
	first, second := uuid.NewString(), uuid.NewString()
	form := validForm()
	form.ProjectIDs = []string{first, second, first}
	form.ProjectBaseBranches = map[string]string{first: "develop", second: ""}

	input, _, err := form.ToNewTask()

	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: first, BaseBranch: "develop"}, {WorkspaceID: second}}, input.Projects)
}

// The primary is never related, and a workspace in both lists is an editable project only (documented on TaskForm):
// the related list the domain receives holds neither the primary nor the editable projects, and keeps its order.
func TestToNewTaskRelatedProjectsExcludeThePrimaryAndTheEditableOnes(t *testing.T) {
	t.Parallel()
	own, shared, related := uuid.NewString(), uuid.NewString(), uuid.NewString()
	form := validForm()
	form.WorkspaceID = own
	form.ProjectIDs = []string{shared, own, shared}
	form.RelatedProjectIDs = []string{own, shared, related, "no-es-uuid"}

	input, _, err := form.ToNewTask()

	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: shared}}, input.Projects)
	assert.Equal(t, []string{related, "no-es-uuid"}, input.RelatedProjectIDs,
		"the invalid id is kept for the domain to refuse; the primary and the editable one are not related")
}

func TestParseTaskFormReadsTheEditableProjectsOfAFormWithoutThem(t *testing.T) {
	t.Parallel()

	form, err := ParseTaskForm(httptest.NewRecorder(), projectsRequest(url.Values{"title": {"x"}}))

	require.NoError(t, err)
	assert.Empty(t, form.ProjectIDs)
	assert.Empty(t, form.ProjectBaseBranches)
}

func TestParseTaskFormIgnoresBaseBranchFieldsOfProjectsThatAreNotChosen(t *testing.T) {
	t.Parallel()
	own, chosen, orphan := uuid.NewString(), uuid.NewString(), uuid.NewString()
	fields := url.Values{
		"workspace_id":                   {own},
		"title":                          {"Fix the login"},
		"prompt":                         {"Investigate the failing login"},
		"project_id":                     {chosen},
		ProjectBaseBranchPrefix + chosen: {"develop"},
		// No project_id for these: an unchecked or primary project must not turn its branch field into an edit.
		ProjectBaseBranchPrefix + orphan: {"release"},
		ProjectBaseBranchPrefix + own:    {"main"},
	}

	form, err := ParseTaskForm(httptest.NewRecorder(), projectsRequest(fields))
	require.NoError(t, err)
	input, _, err := form.ToNewTask()

	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: chosen, BaseBranch: "develop"}}, input.Projects,
		"only the chosen editable project is kept, with its own branch")
	assert.NotContains(t, form.ProjectBaseBranches, orphan)
	assert.NotContains(t, form.ProjectBaseBranches, own)
}
