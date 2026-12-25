package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

const botTaskTestID = "55555555-5555-4555-8555-555555555555"

// The bots see a task as its basic state: id, workspace, title, prompt, status, failure and what it can take now. The images, the
// node, the agent and the limits do not cross the port.
func TestBotTaskOfMapsOnlyTheBasicState(t *testing.T) {
	id, err := tasksmodels.ParseTaskID(botTaskTestID)
	require.NoError(t, err)
	updated := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	failure := "agent stopped"
	task := tasksmodels.Task{
		ID: id, WorkspaceID: "ws-1", Title: "first", Prompt: "the prompt", Status: tasksmodels.StatusFailed,
		Error: &failure, NodeID: "node-1", UpdatedAt: updated,
	}

	got := botTaskOf(task)

	assert.Equal(t, botsoutbound.BotTask{
		ID: botTaskTestID, WorkspaceID: "ws-1", Title: "first", Prompt: "the prompt", Status: "failed", Error: "agent stopped",
		CanStart: false, CanSend: false, UpdatedAt: updated,
	}, got)
}

// A message is offered while the agent is alive, as the app's own screen offers it, and not otherwise.
func TestBotTaskOfOffersAMessageOnlyWhileTheAgentIsAlive(t *testing.T) {
	id, err := tasksmodels.ParseTaskID(botTaskTestID)
	require.NoError(t, err)
	for status, want := range map[tasksmodels.TaskStatus]bool{
		tasksmodels.StatusIdle: true, tasksmodels.StatusRunning: true, tasksmodels.StatusStarting: true,
		tasksmodels.StatusBacklog: false, tasksmodels.StatusAwaitingReview: false, tasksmodels.StatusMerged: false,
	} {
		assert.Equal(t, want, botTaskOf(tasksmodels.Task{ID: id, Status: status}).CanSend, string(status))
	}
}

// Only a backlog task can start, and a backlog task has no failure.
func TestBotTaskOfMarksOnlyBacklogAsStartable(t *testing.T) {
	id, err := tasksmodels.ParseTaskID(botTaskTestID)
	require.NoError(t, err)
	got := botTaskOf(tasksmodels.Task{ID: id, WorkspaceID: "ws-1", Title: "t", Status: tasksmodels.StatusBacklog})
	assert.True(t, got.CanStart)
	assert.Empty(t, got.Error)
	assert.Equal(t, "backlog", got.Status)
}

// A malformed task id is refused before any use case runs: the adapter has no use cases set here, so a call would panic.
func TestBotTasksRefusesAMalformedIDBeforeAnyUseCase(t *testing.T) {
	adapter := &botTasks{}
	_, err := adapter.GetTask(context.Background(), "not-a-uuid")
	require.Error(t, err)
	_, err = adapter.StartTask(context.Background(), "not-a-uuid")
	require.Error(t, err)
}
