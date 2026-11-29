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

// A task without a mode of its own is launched with the default agent mode of the moment, so changing the default
// reaches every launch of the tasks that follow it.

func TestStartTaskWithoutModeFollowsTheDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		defaultMode models.AgentViewMode
		interactive bool
	}{
		{"terminal default", models.AgentViewModeTerminal, true},
		{"chat default", models.AgentViewModeChat, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := newTask(models.StatusBacklog)
			task.ViewMode = ""
			fx := newStartFixture(task)
			fx.lifecycle.WithViewModes(&fakeViewModes{mode: tc.defaultMode})

			_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

			require.NoError(t, err)
			require.Len(t, fx.runtime.started, 1)
			assert.Equal(t, tc.interactive, fx.runtime.started[0].options.Interactive)
		})
	}
}

func TestStartTaskWithItsOwnModeIgnoresTheDefault(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.ViewMode = models.AgentViewModeChat
	fx := newStartFixture(task)
	fx.lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeTerminal})

	_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.False(t, fx.runtime.started[0].options.Interactive)
}

func TestResumeTaskWithoutModeFollowsTheDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		defaultMode models.AgentViewMode
		interactive bool
	}{
		{"terminal default", models.AgentViewModeTerminal, true},
		{"chat default", models.AgentViewModeChat, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := newTask(models.StatusInterrupted)
			task.ViewMode = ""
			fx := newResumeFixture(task)
			fx.lifecycle.WithViewModes(&fakeViewModes{mode: tc.defaultMode})

			require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

			require.Len(t, fx.runtime.started, 1)
			assert.Equal(t, tc.interactive, fx.runtime.started[0].options.Interactive)
		})
	}
}

func TestNewSessionWithoutModeFollowsTheDefault(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	task.ViewMode = ""

	terminal := newResumeFixture(task)
	terminal.lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeTerminal})
	err := terminal.newSession(flushRecorder{runtime: terminal.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID)
	require.Error(t, err, "a task that follows a terminal default has no new session")
	assert.Empty(t, terminal.runtime.started)

	chat := newResumeFixture(task)
	chat.lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeChat})
	require.NoError(t, chat.newSession(flushRecorder{runtime: chat.runtime}, application.NewRestartGuard()).Execute(context.Background(), task.ID))
	require.Len(t, chat.runtime.started, 1)
	assert.False(t, chat.runtime.started[0].options.Interactive)
}

func TestRelatedRestartWithoutModeFollowsTheDefault(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	task.ViewMode = ""
	fx := newResumeFixture(task)
	fx.lifecycle.WithViewModes(&fakeViewModes{mode: models.AgentViewModeTerminal})
	fx.runtime.running[task.ID] = true
	fx.related.stored[task.ID.String()] = []string{"ws-api"}
	restarter := fx.restarter(fx.sink, flushRecorder{runtime: fx.runtime}, application.NewRestartGuard())
	defer restarter.Close()

	_, err := restarter.Request(context.Background(), task.ID, relatedSection)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.True(t, fx.runtime.started[0].options.Interactive)
}
