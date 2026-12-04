package app

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	jiraoutbound "iworkflow/internal/modules/jira/domain/ports/outbound"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	taskspersistence "iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
)

// The conversion of a Jira issue creates the task with its editable projects (and their base branches) and its related
// projects, through the real tasks module.
func TestJiraConversionCreatesTheTaskWithItsEditableProjects(t *testing.T) {
	t.Parallel()
	db := dbtest.New(t)
	primary, editable, related := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{primary, editable, related} {
		_, err := db.Exec(`INSERT INTO workspaces (id, name, path, base_branch, created_at) VALUES (?, ?, ?, 'main', '2026-01-01T00:00:00Z')`,
			id, "ws-"+id[:8], "/repos/"+id)
		require.NoError(t, err)
	}
	application := composeOn(t, db)
	bridge := &jiraTaskCreation{create: application.tasks.Create}
	ctx := context.Background()

	created, err := bridge.Create(ctx, jiraoutbound.NewLinkedTask{
		WorkspaceID:       primary,
		Title:             "Tarea",
		Prompt:            "Prompt",
		Priority:          jiramodels.PriorityHintNormal,
		RelatedProjectIDs: []string{related},
		Projects:          []jiraoutbound.NewLinkedProject{{WorkspaceID: editable, BaseBranch: "develop"}},
	})

	require.NoError(t, err)
	taskID := tasksmodels.TaskIDFromUUID(uuid.MustParse(created.TaskID))
	projects, err := taskspersistence.NewTaskProjectRepository(db).ListByTask(ctx, taskID)
	require.NoError(t, err)
	require.Len(t, projects, 1)
	assert.Equal(t, editable, projects[0].WorkspaceID)
	assert.Equal(t, "develop", projects[0].BaseBranch)
	relatedProjects, err := application.tasks.ListRelatedProjects.Execute(ctx, taskID)
	require.NoError(t, err)
	require.Len(t, relatedProjects, 1)
	assert.Equal(t, related, relatedProjects[0].ID)
}
