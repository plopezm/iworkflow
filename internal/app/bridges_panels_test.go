package app

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	codehostingcomponents "iworkflow/internal/modules/code_hosting/presentation/components"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	taskspersistence "iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

// renderHTML renders a component to its HTML.
func renderHTML(t *testing.T, component templ.Component) string {
	t.Helper()
	var buffer bytes.Buffer
	require.NoError(t, component.Render(context.Background(), &buffer))
	return buffer.String()
}

// registerNamedRepository registers a fresh git repository as a workspace with the given name.
func registerNamedRepository(t *testing.T, application *App, name string) workspacesmodels.Workspace {
	t.Helper()
	repo := t.TempDir()
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "-c", "user.name=iworkflow", "-c", "user.email=iworkflow@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	workspace, err := application.workspaces.Register.Execute(context.Background(), workspacesmodels.NewWorkspace{Name: name, Path: repo})
	require.NoError(t, err)
	return workspace
}

// The PR/MR tab of a multi-project task has one block per repository, primary first, each titled with its workspace
// name; the primary block keeps the plain endpoint and the extra project targets its own workspace.
func TestMergeRequestTabOfAMultiProjectTaskRendersOnePanelPerProject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerNamedRepository(t, application, "Backend")
	extra := registerNamedRepository(t, application, "Frontend")
	task := startTask(t, application, createTask(t, application, primary))
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))
	panels := &taskPanels{get: application.tasks.Get, lifecycle: application.tasks.Lifecycle, workspaces: application.workspaces.Get}

	html := renderHTML(t, panels.MergeRequestPanel(ctx, task.ID.String()))

	assert.Equal(t, 2, strings.Count(html, `data-testid="mr-project"`))
	assert.Contains(t, html, ">Backend</h3>")
	assert.Contains(t, html, ">Frontend</h3>")
	assert.Less(t, strings.Index(html, ">Backend</h3>"), strings.Index(html, ">Frontend</h3>"), "the primary project comes first")
	assert.Contains(t, html, `id="code-host-mr-`+task.ID.String()+`"`)
	assert.Contains(t, html, `hx-get="/code-host/tasks/`+task.ID.String()+`/merge-request"`)
	assert.Contains(t, html, `hx-get="/code-host/tasks/`+task.ID.String()+`/merge-request?workspace=`+extra.ID.String()+`"`)
}

// A single-project task keeps exactly the single panel it always had: no heading, no workspace.
func TestMergeRequestTabOfASingleProjectTaskIsTheOldSinglePanel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	task := startTask(t, application, createTask(t, application, registerRepository(t, application)))
	panels := &taskPanels{get: application.tasks.Get, lifecycle: application.tasks.Lifecycle, workspaces: application.workspaces.Get}

	html := renderHTML(t, panels.MergeRequestPanel(ctx, task.ID.String()))

	want := renderHTML(t, codehostingcomponents.TaskMergeRequestPanel(codehostingcomponents.TaskMergeRequestPanelProps{TaskID: task.ID.String()}))
	assert.Equal(t, want, html)
	assert.NotContains(t, html, "mr-project")
}

// Without the lifecycle the tab cannot see the other projects, so it shows the single panel of the primary repository.
func TestMergeRequestTabWithoutLifecycleIsTheSinglePanel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerNamedRepository(t, application, "Backend")
	extra := registerNamedRepository(t, application, "Frontend")
	task := startTask(t, application, createTask(t, application, primary))
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))
	panels := &taskPanels{get: application.tasks.Get, workspaces: application.workspaces.Get}

	html := renderHTML(t, panels.MergeRequestPanel(ctx, task.ID.String()))

	want := renderHTML(t, codehostingcomponents.TaskMergeRequestPanel(codehostingcomponents.TaskMergeRequestPanelProps{TaskID: task.ID.String()}))
	assert.Equal(t, want, html)
}

// A failed read of the repositories is logged and never fails the tab: it shows the single panel.
func TestMergeRequestTabWhenTheRepositoriesCannotBeReadIsTheSinglePanel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerNamedRepository(t, application, "Backend")
	extra := registerNamedRepository(t, application, "Frontend")
	task := startTask(t, application, createTask(t, application, primary))
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))
	_, err := db.Exec(`DROP TABLE task_projects`)
	require.NoError(t, err)
	panels := &taskPanels{get: application.tasks.Get, lifecycle: application.tasks.Lifecycle, workspaces: application.workspaces.Get}

	html := renderHTML(t, panels.MergeRequestPanel(ctx, task.ID.String()))

	want := renderHTML(t, codehostingcomponents.TaskMergeRequestPanel(codehostingcomponents.TaskMergeRequestPanelProps{TaskID: task.ID.String()}))
	assert.Equal(t, want, html)
}
