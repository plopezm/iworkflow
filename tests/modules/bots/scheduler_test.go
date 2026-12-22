package bots_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// quietWindow is how long a test waits to see that nothing happens.
const quietWindow = 150 * time.Millisecond

// expectNoRun fails the test when the runner is called within the quiet window.
func expectNoRun(t *testing.T, f *schFixture) {
	t.Helper()
	select {
	case prompt := <-f.runner.started:
		t.Fatalf("the bot ran although nothing was due (prompt %q)", prompt)
	case <-time.After(quietWindow):
	}
}

func TestRecurringScheduleRunsAtItsTimeAndIsRecorded(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada día a las 11:00")
	f.start()

	f.awaitTimer()
	f.clock.Advance(time.Hour) // 10:00 -> 11:00 in Madrid
	prompt := <-f.runner.started
	assert.Equal(t, "Check the inbox and report what is urgent.", prompt, "without skills the run gets the prompt as written")

	calls := f.runner.Calls()
	require.Len(t, calls, 1)
	assert.Equal(t, "alpha", calls[0].BotID)
	assert.Equal(t, models.SessionCron, calls[0].Kind, "scheduled runs are cron sessions")
	assert.Empty(t, calls[0].SessionID, "each run starts a session of its own")

	execution := f.awaitStatus("alpha", schedule.ID(), models.ExecutionSucceeded)
	assert.Equal(t, models.OriginScheduled, execution.Origin())
	assert.Equal(t, "done", execution.Output())
	assert.Equal(t, "sess-alpha", execution.SessionID())
	assert.False(t, execution.FinishedAt().IsZero())

	// The next run is the following day, so nothing else runs inside the hour.
	f.clock.Advance(time.Hour)
	expectNoRun(t, f)

	history, err := f.executions.Execute(ctx, "alpha", schedule.ID(), 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
}

func TestPausedScheduleNeverFires(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")
	_, err := f.pause.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	f.start()

	f.clock.Advance(3 * time.Hour)
	expectNoRun(t, f)
	history, err := f.executions.Execute(ctx, "alpha", schedule.ID(), 10)
	require.NoError(t, err)
	assert.Empty(t, history)
}

func TestPausedBotRecordsSkippedRunsInsteadOfRunning(t *testing.T) {
	f := newSchFixture(t, true)
	schedule := f.oneSchedule("cada hora")
	f.start()

	f.awaitTimer()
	f.clock.Advance(time.Hour)
	execution := f.awaitStatus("alpha", schedule.ID(), models.ExecutionSkipped)
	assert.Contains(t, execution.Error(), "paused")
	expectNoRun(t, f)
}

func TestOneShotScheduleRunsOnceAndThenIsCompleted(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("en 10 minutos")
	assert.Equal(t, models.ScheduleOnce, schedule.Kind())
	f.start()

	f.awaitTimer()
	f.clock.Advance(10 * time.Minute)
	<-f.runner.started
	assert.Equal(t, models.ExecutionSucceeded, f.awaitStatus("alpha", schedule.ID(), models.ExecutionSucceeded).Status())

	f.clock.Advance(24 * time.Hour)
	expectNoRun(t, f)

	renamed, err := f.edit.Execute(ctx, "alpha", schedule.ID(), application.ScheduleEdit{Name: strPtr("Renamed")})
	require.NoError(t, err)
	assert.True(t, renamed.Completed(), "renaming a finished one-shot keeps it finished")
	f.clock.Advance(time.Hour)
	expectNoRun(t, f)

	views, err := f.list.Execute(ctx, "alpha")
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.True(t, views[0].Schedule.Completed())
	assert.True(t, views[0].NextRun.IsZero(), "a completed schedule has no next run")

	_, err = f.resume.Execute(ctx, "alpha", schedule.ID())
	assert.ErrorIs(t, err, berrors.ErrScheduleCompleted, "a finished one-shot cannot be resumed; run it now instead")
}

func TestRunNowStartsARunAndStopEndsIt(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")
	f.runner.block = make(chan struct{})
	f.start()

	execution, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	assert.Equal(t, models.OriginManual, execution.Origin())
	assert.Equal(t, models.ExecutionRunning, execution.Status())
	<-f.runner.started

	require.NoError(t, f.stop.Execute(ctx, "alpha", execution.ID()))
	stopped := f.awaitStatus("alpha", schedule.ID(), models.ExecutionStopped)
	assert.Equal(t, execution.ID(), stopped.ID())
	<-f.runner.returned

	assert.ErrorIs(t, f.stop.Execute(ctx, "alpha", execution.ID()), berrors.ErrExecutionNotRunning, "a finished run cannot be stopped again")
	assert.ErrorIs(t, f.stop.Execute(ctx, "beta", execution.ID()), berrors.ErrExecutionNotRunning, "another bot cannot stop it")
}

func TestSchedulerRunWaitsForItsRunsBeforeReturning(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")
	release := make(chan struct{})
	f.runner.block = release
	f.runner.ignoreCancel = true // the run keeps going after its context ends, until released
	stop := f.start()

	_, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	<-f.runner.started

	done := make(chan error, 1)
	go func() { done <- stop() }()
	select {
	case err := <-done:
		t.Fatalf("Run returned while a run was still going: the goroutine would be left behind (error: %v)", err)
	case <-time.After(quietWindow):
	}

	close(release)
	require.NoError(t, <-done)
	select {
	case <-f.runner.returned:
	default:
		t.Fatal("Run returned before the run's function did")
	}
}

func TestAnOverlappingRunIsSkippedAndAManualRunIsRefused(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")
	f.runner.block = make(chan struct{})
	defer close(f.runner.block)
	f.start()

	_, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	<-f.runner.started

	_, err = f.runNow.Execute(ctx, "alpha", schedule.ID())
	assert.ErrorIs(t, err, berrors.ErrScheduleRunning)

	f.awaitTimer()
	f.clock.Advance(time.Hour)
	skipped := f.awaitStatus("alpha", schedule.ID(), models.ExecutionSkipped)
	assert.Contains(t, skipped.Error(), "still running")
	assert.Len(t, f.runner.Calls(), 1, "the due run did not start a second execution")
}

func TestTheConcurrencyCapRefusesTheFifthRun(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	f.runner.block = make(chan struct{})
	defer close(f.runner.block)
	f.start()

	var schedules []models.Schedule
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		schedule, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: name, Prompt: "work " + name, When: "cada hora"})
		require.NoError(t, err)
		schedules = append(schedules, schedule)
	}
	for _, schedule := range schedules[:4] {
		_, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
		require.NoError(t, err)
		<-f.runner.started
	}
	_, err := f.runNow.Execute(ctx, "alpha", schedules[4].ID())
	assert.ErrorIs(t, err, berrors.ErrTooManyRuns, "at most four runs go on at once")
}

func TestRunsLeftRunningByAnEarlierProcessAreMarkedFailed(t *testing.T) {
	f := newSchFixture(t, false)
	schedule := f.oneSchedule("cada hora")
	past := schNow(t).Add(-time.Hour)
	orphan, err := models.RestoreExecution("orphan", schedule.ID(), "alpha", models.OriginScheduled, models.ExecutionRunning, past, time.Time{}, "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveExecution(context.Background(), orphan))

	f.start()
	failed := f.awaitStatus("alpha", schedule.ID(), models.ExecutionFailed)
	assert.Contains(t, failed.Error(), "interrupted")
	assert.False(t, failed.FinishedAt().IsZero())
}

func TestTriggerAndRunRefusedWhenTheSchedulerIsNotRunning(t *testing.T) {
	f := newSchFixture(t, false)
	schedule := f.oneSchedule("cada hora")
	_, err := f.runNow.Execute(context.Background(), "alpha", schedule.ID())
	assert.ErrorIs(t, err, berrors.ErrSchedulerStopped)
}

func TestSchedulerRefusesASecondRun(t *testing.T) {
	f := newSchFixture(t, false)
	f.oneSchedule("cada hora")
	f.start()
	f.awaitTimer() // the loop is running once it sleeps on a timer
	err := f.scheduler.Run(context.Background())
	assert.ErrorIs(t, err, berrors.ErrSchedulerRunning)
}

func TestRunPromptCarriesTheAttachedSkills(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora", "triage", "probe")
	f.start()

	_, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	prompt := <-f.runner.started
	assert.Contains(t, prompt, "Check the inbox and report what is urgent.")
	assert.Contains(t, prompt, "Sort by urgency.", "a markdown skill's instructions are part of the run")
	assert.Contains(t, prompt, "probe", "a script skill is named so the bot can run it")
	assert.Contains(t, prompt, "skill_run")
}

func TestExecutionHistoryIsPerBot(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")
	f.start()
	_, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	assert.Equal(t, models.ExecutionSucceeded, f.awaitStatus("alpha", schedule.ID(), models.ExecutionSucceeded).Status())

	mine, err := f.executions.Execute(ctx, "alpha", "", 10)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	theirs, err := f.executions.Execute(ctx, "beta", "", 10)
	require.NoError(t, err)
	assert.Empty(t, theirs)
}
