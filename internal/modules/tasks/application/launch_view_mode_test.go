package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A terminal task asks for the agent's own terminal UI on every launch; a chat task never does.

func TestStartTaskAsksForTheTerminalUIOfATerminalTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.ViewMode = models.AgentViewModeTerminal
	fx := newStartFixture(task)

	_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.True(t, fx.runtime.started[0].options.Interactive)
}

func TestStartTaskKeepsTheChatForAChatTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.ViewMode = models.AgentViewModeChat
	fx := newStartFixture(task)

	_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.False(t, fx.runtime.started[0].options.Interactive)
}

func TestResumeTaskAsksForTheTerminalUIOfATerminalTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	task.ViewMode = models.AgentViewModeTerminal
	fx := newResumeFixture(task)

	require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.True(t, fx.runtime.started[0].options.Interactive)
	assert.True(t, fx.runtime.started[0].resume)
}

func TestResumeTaskKeepsTheChatForAChatTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	task.ViewMode = models.AgentViewModeChat
	fx := newResumeFixture(task)

	require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.False(t, fx.runtime.started[0].options.Interactive)
}

func TestNewSessionIsRefusedForATerminalTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	task.ViewMode = models.AgentViewModeTerminal
	fx := newResumeFixture(task)

	err := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID)

	require.Error(t, err)
	assert.Empty(t, fx.runtime.calls, "the agent must not be stopped")
	assert.Empty(t, fx.runtime.started)
	assert.Zero(t, fx.repo.eventDeletes)
	assert.Equal(t, task, fx.repo.tasks[task.ID])
}

func TestNewSessionKeepsTheChatOfAChatTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	task.ViewMode = models.AgentViewModeChat
	fx := newResumeFixture(task)

	err := fx.newSession(flushRecorder{runtime: fx.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.False(t, fx.runtime.started[0].options.Interactive)
}
