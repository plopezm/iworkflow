package app

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
)

// insertTaskWithWorkspace stores one workspace and one idle task of it, so a btw question can reference the task.
func insertTaskWithWorkspace(t *testing.T, db *sql.DB, workspaceID string, taskID string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO workspaces (id, name, path, base_branch, created_at) VALUES (?, 'demo', '/repos/btw', 'main', '2026-01-01T00:00:00Z')`, workspaceID)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO tasks (id, workspace_id, title, prompt, branch, base_branch, worktree_path, status, created_at, updated_at)
		VALUES (?, ?, 'btw', 'p', 'iwf/btw', 'main', '/tmp/btw', 'idle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, taskID, workspaceID)
	require.NoError(t, err)
}

// A btw question that a previous process left streaming is failed by Start, before the server listens. The question
// is written to the database before the composition, as a restart finds it: the test reads it through the use case
// and sees the message that says why it has no answer. Start is the wiring under test, not the reconciliation itself.
func TestStartFailsTheBtwQuestionsLeftStreamingByTheLastProcess(t *testing.T) {
	db := dbtest.New(t)
	workspaceID := uuid.NewString()
	taskUUID := uuid.New()
	insertTaskWithWorkspace(t, db, workspaceID, taskUUID.String())
	taskID := tasksmodels.TaskIDFromUUID(taskUUID)
	ctx := context.Background()
	questions := persistence.NewTaskBtwQuestionRepository(db)
	require.NoError(t, questions.Add(ctx, tasksmodels.StoredBtwQuestion{
		ID:       uuid.NewString(),
		TaskID:   taskID,
		Question: "¿Qué quedó a medias?",
		Status:   tasksmodels.BtwTurnStreaming,
		AskedAt:  time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
	}))
	application := composeOn(t, db)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		assert.NoError(t, application.Shutdown(stopCtx))
	})

	require.NoError(t, application.Start(ctx))

	conversations, err := application.tasks.Btw.Conversations(ctx, taskID)
	require.NoError(t, err)
	require.Len(t, conversations, 1)
	require.Len(t, conversations[0].Turns, 1)
	listed := conversations[0].Turns[0]
	assert.Equal(t, tasksmodels.BtwTurnFailed, listed.Status)
	assert.Equal(t, "the answer was interrupted by a restart", listed.Error)
	assert.NotNil(t, listed.EndedAt)
}
