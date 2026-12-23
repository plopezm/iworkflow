package bots_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
)

// Regression tests for the scheduler findings of the verifier on the bots schedules (S5 of odd/tasks/bots.md).

// madrid returns the Europe/Madrid zone the schedule fixtures read times in.
func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	require.NoError(t, err)
	return loc
}

// drainRunner reads the runner's channels in the background so runs never block on them, and counts the runs that
// started. The goroutine stops when the test ends.
func drainRunner(t *testing.T, f *schFixture) *atomic.Int32 {
	t.Helper()
	var started atomic.Int32
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case <-f.runner.started:
				started.Add(1)
			case <-f.runner.returned:
			}
		}
	}()
	return &started
}

// promptsRun reports whether a run with the prompt has started.
func promptsRun(f *schFixture, prompt string) bool {
	for _, call := range f.runner.Calls() {
		if call.Text == prompt {
			return true
		}
	}
	return false
}

func TestCronThatNeverFiresIsRefusedOnCreateAndEdit(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()

	_, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Never", Prompt: "x", When: "0 9 31 2 *"})
	assert.ErrorIs(t, err, berrors.ErrInvalidSchedule, "30 February never comes, so the schedule is refused")
	count, err := f.repo.CountSchedules(ctx, "alpha")
	require.NoError(t, err)
	assert.Zero(t, count, "a refused schedule is not stored")

	existing := f.oneSchedule("cada hora")
	_, err = f.edit.Execute(ctx, "alpha", existing.ID(), application.ScheduleEdit{When: strPtr("0 9 31 2 *")})
	assert.ErrorIs(t, err, berrors.ErrInvalidSchedule)
	stored, err := f.repo.GetSchedule(ctx, "alpha", existing.ID())
	require.NoError(t, err)
	assert.Equal(t, "0 * * * *", stored.Cron(), "a refused edit leaves the schedule as it was")
}

func TestAStoredCronThatNeverFiresNeverRuns(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	spec := models.ScheduleSpec{Name: "Never", Prompt: "x", Kind: models.ScheduleRecurring, Cron: "0 9 31 2 *", Timezone: "Europe/Madrid"}
	ghost, err := models.NewSchedule("ghost", "alpha", spec, schNow(t))
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveSchedule(ctx, ghost), "a row written before the check exists")
	started := drainRunner(t, f)
	f.start()

	f.clock.Advance(48 * time.Hour)
	expectNoRun(t, f)
	assert.Zero(t, started.Load(), "a zero next firing is never treated as due")
	assert.True(t, f.scheduler.Running())
}

// gatedRuns is a schedule store whose first run record for one schedule waits until the test releases it. The test uses
// the gap to delete that schedule, which is the race between a firing and a deletion.
type gatedRuns struct {
	outbound.ScheduleRepository
	gate    string
	reached chan struct{}
	release chan struct{}
	once    sync.Once
}

// SaveExecution holds the first record of the gated schedule until the release.
func (g *gatedRuns) SaveExecution(ctx context.Context, execution models.Execution) error {
	if execution.ScheduleID() == g.gate {
		g.once.Do(func() {
			close(g.reached)
			<-g.release
		})
	}
	return g.ScheduleRepository.SaveExecution(ctx, execution)
}

func TestADeletedScheduleDoesNotStopTheScheduler(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	gone := f.oneSchedule("cada hora")
	_, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Kept", Prompt: "second run", When: "cada hora"})
	require.NoError(t, err)
	gate := &gatedRuns{ScheduleRepository: f.repo, gate: gone.ID(), reached: make(chan struct{}), release: make(chan struct{})}
	f.scheduler = application.NewScheduler(application.SchedulerDeps{
		Schedules: gate, Bots: f.repo, Skills: f.deps.Skills, Runner: f.runner, Cron: cronparser.New(),
		Clock: f.clock, IDs: f.deps.IDs, MaxRunning: 4,
	})
	f.start()

	f.awaitTimer()
	f.clock.Advance(time.Hour)
	<-gate.reached // the firing of the first schedule is in progress
	// The deletion lands in the gap, without a wake, as a deletion that races the clock does.
	require.NoError(t, f.repo.DeleteSchedule(ctx, "alpha", gone.ID()))
	close(gate.release)

	waitFor(t, "the other schedule still runs", func() bool { return promptsRun(f, "second run") })
	assert.True(t, f.scheduler.Running(), "one schedule that vanished does not end the loop")
}

func TestAOneShotRefusedByTheCapStaysPendingAndRunsLater(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	f.runner.block = make(chan struct{})
	f.start()

	for _, name := range []string{"one", "two", "three", "four"} {
		schedule, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: name, Prompt: "work " + name, When: "cada hora"})
		require.NoError(t, err)
		_, err = f.runNow.Execute(ctx, "alpha", schedule.ID())
		require.NoError(t, err)
		<-f.runner.started
	}
	later, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Later", Prompt: "later", When: "en 10 minutos"})
	require.NoError(t, err)

	f.awaitTimer()
	f.clock.Advance(10 * time.Minute)
	expectNoRun(t, f)
	stored, err := f.repo.GetSchedule(ctx, "alpha", later.ID())
	require.NoError(t, err)
	assert.False(t, stored.Completed(), "a one-shot the cap refused is still pending")
	history, err := f.executions.Execute(ctx, "alpha", later.ID(), 10)
	require.NoError(t, err)
	assert.Empty(t, history, "a refused one-shot leaves no skipped record behind")

	close(f.runner.block)
	assert.Equal(t, later.ID(), f.awaitStatus("alpha", later.ID(), models.ExecutionSucceeded).ScheduleID())
	assert.True(t, promptsRun(f, "later"), "the one-shot runs once there is room")
}

func TestAOneShotOfAPausedBotStaysPendingUntilTheBotResumes(t *testing.T) {
	f := newSchFixture(t, true)
	ctx := context.Background()
	later, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Later", Prompt: "later", When: "en 10 minutos"})
	require.NoError(t, err)
	f.start()

	f.awaitTimer()
	f.clock.Advance(10 * time.Minute)
	expectNoRun(t, f)
	stored, err := f.repo.GetSchedule(ctx, "alpha", later.ID())
	require.NoError(t, err)
	assert.False(t, stored.Completed(), "a paused bot keeps its one-shot pending")

	resumed, err := models.NewBot("alpha", models.BotSpec{
		Name: "alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha",
		Toolsets: []models.Toolset{models.ToolCronJobs, models.ToolNotify, models.ToolSkills},
	})
	require.NoError(t, err)
	require.NoError(t, f.repo.UpdateBot(ctx, resumed))

	f.awaitTimer()
	f.clock.Advance(time.Minute)
	assert.Equal(t, later.ID(), f.awaitStatus("alpha", later.ID(), models.ExecutionSucceeded).ScheduleID())
	assert.True(t, promptsRun(f, "later"))
}

func TestAnUnreadableScheduleRowIsSkippedAndTheOthersStillRun(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	bad := f.oneSchedule("cada hora")
	_, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Good", Prompt: "good run", When: "cada hora"})
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `UPDATE bot_schedules SET skills = '{not a list' WHERE id = ?`, bad.ID())
	require.NoError(t, err)
	f.start()

	f.awaitTimer()
	f.clock.Advance(time.Hour)
	waitFor(t, "the readable schedule runs", func() bool { return promptsRun(f, "good run") })
	assert.True(t, f.scheduler.Running(), "one unreadable row does not stop the scheduler")
}

func TestTheRepeatedHourOfTheAutumnChangeFiresOnce(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	// Madrid's clocks go back on 25 October 2026 at 03:00, so 02:30 happens twice that morning.
	f.clock.now = time.Date(2026, 10, 24, 12, 0, 0, 0, madrid(t))
	schedule, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Dst", Prompt: "dst run", When: "30 2 * * *"})
	require.NoError(t, err)
	f.start()

	f.awaitTimer()
	f.clock.Advance(14*time.Hour + 45*time.Minute) // 02:45 CEST, after the first 02:30
	assert.Equal(t, schedule.ID(), f.awaitStatus("alpha", schedule.ID(), models.ExecutionSucceeded).ScheduleID())
	<-f.runner.started // the first run is the one expected
	f.awaitTimer()
	f.clock.Advance(time.Hour) // 02:45 CET, after the second 02:30 that the clock also reaches
	expectNoRun(t, f)

	history, err := f.executions.Execute(ctx, "alpha", schedule.ID(), 10)
	require.NoError(t, err)
	assert.Len(t, history, 1, "the repeated 02:30 fires once")
}

func TestCadencesTheCronCannotKeepAreRefused(t *testing.T) {
	now := scheduleNow(t)
	for _, text := range []string{"cada 45 minutos", "cada 7 horas", "every 7 minutes", "every 5 hours"} {
		t.Run(text, func(t *testing.T) {
			_, err := models.ParseWhen(text, now)
			assert.ErrorIs(t, err, berrors.ErrInvalidSchedule, "cron cannot space these evenly; refuse instead of drifting")
		})
	}
	when, err := models.ParseWhen("cada 6 horas", now)
	require.NoError(t, err)
	assert.Equal(t, "0 */6 * * *", when.Cron, "a cadence that divides the day is kept as asked")
}

func TestCronJobListShowsTheRunsInProgressSoTheyCanBeStopped(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")
	f.runner.block = make(chan struct{})
	f.start()
	tool, _ := cronToolFor(t, f, "alpha")

	execution, err := f.runNow.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	<-f.runner.started

	list, err := callTool(t, tool, map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, list, execution.ID(), "the run in progress is listed with the id stop needs")

	close(f.runner.block)
	assert.Equal(t, execution.ID(), f.awaitStatus("alpha", schedule.ID(), models.ExecutionSucceeded).ID())
	list, err = callTool(t, tool, map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.NotContains(t, list, execution.ID(), "a run that ended is no longer listed as in progress")
}

// noMemoryFiles stands in for the memory files: DeleteBot only removes them, and the test has none to remove.
type noMemoryFiles struct{ outbound.MemoryStores }

// Delete reports that the bot's memory file is gone.
func (noMemoryFiles) Delete(context.Context, string) error { return nil }

func TestDeletingABotStopsItsRunsAndItsSchedulesStopFiring(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	alpha := f.oneSchedule("cada hora")
	_, err := f.create.Execute(ctx, "beta", application.ScheduleInput{Name: "Beta", Prompt: "beta run", When: "cada hora"})
	require.NoError(t, err)
	f.runner.block = make(chan struct{}) // a run holds until it is cancelled
	f.start()

	_, err = f.runNow.Execute(ctx, "alpha", alpha.ID())
	require.NoError(t, err)
	<-f.runner.started

	require.NoError(t, application.NewDeleteBot(f.repo, noMemoryFiles{}, f.scheduler, nil).Execute(ctx, "alpha"))
	select {
	case <-f.runner.returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the run of the deleted bot was not cancelled")
	}

	f.awaitTimer()
	f.clock.Advance(time.Hour)
	waitFor(t, "the other bot's schedule still runs", func() bool { return promptsRun(f, "beta run") })
	assert.True(t, f.scheduler.Running())
	alphaRuns := 0
	for _, call := range f.runner.Calls() {
		if call.BotID == "alpha" {
			alphaRuns++
		}
	}
	assert.Equal(t, 1, alphaRuns, "the deleted bot's schedule never fires again")
}
