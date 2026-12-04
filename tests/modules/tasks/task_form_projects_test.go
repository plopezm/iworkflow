package tasks_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/tasks/domain/models"
)

// The create form stores the editable projects in the order chosen, each with the base branch picked for it.
func TestCreateTaskStoresTheEditableProjectsWithTheirBaseBranch(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	own := insertWorkspace(t, repo.DB, t.TempDir())
	api := insertWorkspace(t, repo.DB, t.TempDir())
	web := insertWorkspace(t, repo.DB, t.TempDir())
	_, router := boardRouter(t, repo)
	fields := createFields(own)
	fields["project_id"] = []string{api, web}
	fields["project_base_branch_"+web] = []string{"origin/develop"}

	recorder, _ := doMultipart(t, router, "/board/tasks", fields, nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, taskCount(t, repo))
	stored, err := repo.Projects.ListByTask(bg(), relatedTaskID(t, repo))
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: api}, {WorkspaceID: web, BaseBranch: "origin/develop"}}, stored)
}

// A bad base branch of an editable project refuses the whole form: nothing is stored, the tab stays open.
func TestCreateTaskRefusesAnOptionLikeBranchOfAnEditableProject(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	own := insertWorkspace(t, repo.DB, t.TempDir())
	api := insertWorkspace(t, repo.DB, t.TempDir())
	_, router := boardRouter(t, repo)
	fields := createFields(own)
	fields["project_id"] = []string{api}
	fields["project_base_branch_"+api] = []string{"-x"}

	recorder, _ := doMultipart(t, router, "/board/tasks", fields, nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, recorder.Header().Get("HX-Trigger"), "a rejected form does not refresh the board")
	assert.Equal(t, 0, taskCount(t, repo), "nothing is stored from a rejected form")
}

// A backlog task has no worktree yet, so its editable projects are chosen on the edit page like on the create page: the
// save replaces them with the posted ones, each with its base branch, and the page shows the stored ones again.
func TestEditTaskReplacesTheEditableProjectsAndTheEditPageShowsThem(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	own := insertWorkspace(t, repo.DB, t.TempDir())
	api := insertWorkspace(t, repo.DB, t.TempDir())
	web := insertWorkspace(t, repo.DB, t.TempDir())
	module, router := boardRouter(t, repo)
	fields := createFields(own)
	fields["project_id"] = []string{api}
	recorder, _ := doMultipart(t, router, "/board/tasks", fields, nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	id := relatedTaskID(t, repo)
	shown := renderTab(t, module, "task_edit", dock.Params{"id": id.String()})
	assert.Contains(t, shown, `data-chosen-row data-workspace-id="`+api+`" data-mode="edit"`, "the stored editable project is listed on the edit page")

	edit := url.Values{"title": {"Renamed"}, "prompt": {"Investigate again"}, "priority": {"normal"}, "project_id": {web}}
	recorder, _ = doMultipart(t, router, "/tasks/"+id.String()+"/update", edit, nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, []string{web}, projectRows(t, repo.DB, id), "the edit replaces the editable projects")
}
