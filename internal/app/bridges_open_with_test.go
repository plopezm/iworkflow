package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	openwitherrors "iworkflow/internal/modules/open_with/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	taskspersistence "iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
)

// openWithWorktreesOf reads the worktrees of a composed application the way the open_with module does.
func openWithWorktreesOf(application *App) *openWithWorktrees {
	return &openWithWorktrees{get: application.tasks.Get, lifecycle: application.tasks.Lifecycle, workspaces: application.workspaces.Get}
}

// The editable projects of a multi-project task are the primary repository and the extra projects, labelled with
// their workspace names. A related project is read-only context and is never one of them.
func TestOpenWithProjectsListsTheEditableProjectsOfAMultiProjectTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerNamed(t, application, "api")
	extra := registerNamed(t, application, "web")
	related := registerNamed(t, application, "docs")
	created, err := application.tasks.Create.Execute(ctx, tasksmodels.NewTask{
		WorkspaceID: primary.ID.String(), Title: "Arregla el login", Prompt: "Revisa el formulario",
		RelatedProjectIDs: []string{related.ID.String()},
	})
	require.NoError(t, err)
	task := startTask(t, application, created.Task)
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))

	projects, err := openWithWorktreesOf(application).Projects(ctx, task.ID.String())

	require.NoError(t, err)
	require.Len(t, projects, 2)
	assert.Equal(t, primary.ID.String(), projects[0].ID)
	assert.Equal(t, "api", projects[0].Label)
	assert.Equal(t, extra.ID.String(), projects[1].ID)
	assert.Equal(t, "web", projects[1].Label)
	assert.Equal(t, task.WorktreePath, filepath.Dir(projects[0].Path), "each project lives in the container of the task")
	assert.Equal(t, task.WorktreePath, filepath.Dir(projects[1].Path))
	assert.NotEqual(t, projects[0].Path, projects[1].Path)
	for _, project := range projects {
		assert.NotEqual(t, related.ID.String(), project.ID, "a read-only related project is not an editable project")
	}

	container, err := openWithWorktreesOf(application).Path(ctx, task.ID.String())
	require.NoError(t, err)
	assert.Equal(t, task.WorktreePath, container, "the task folder stays the default of the launch")
}

func TestOpenWithProjectsListsTheOnlyWorktreeOfASingleProjectTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	primary := registerNamed(t, application, "api")
	task := startTask(t, application, createTask(t, application, primary))

	projects, err := openWithWorktreesOf(application).Projects(ctx, task.ID.String())

	require.NoError(t, err)
	require.Len(t, projects, 1)
	assert.Equal(t, primary.ID.String(), projects[0].ID)
	assert.Equal(t, "api", projects[0].Label)
	assert.Equal(t, task.WorktreePath, projects[0].Path)
}

func TestOpenWithProjectsReportsATaskWithoutWorktree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	primary := registerNamed(t, application, "api")
	backlog := createTask(t, application, primary)

	_, err := openWithWorktreesOf(application).Projects(ctx, backlog.ID.String())
	require.ErrorIs(t, err, openwitherrors.ErrWorktreeNotFound)

	_, err = openWithWorktreesOf(application).Projects(ctx, "not-a-task")
	require.ErrorIs(t, err, openwitherrors.ErrWorktreeNotFound)
}
