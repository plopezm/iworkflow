package bots_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// schClock is a clock the test moves by hand. A timer from After fires when the clock reaches its deadline.
type schClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []schTimer
}

type schTimer struct {
	at time.Time
	ch chan time.Time
}

// newSchClock starts the clock at now.
func newSchClock(now time.Time) *schClock { return &schClock{now: now} }

// Now returns the clock's instant.
func (c *schClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// After returns a channel that fires when the clock reaches now+d. A deadline that is not in the future fires at once.
func (c *schClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	at := c.now.Add(d)
	if !at.After(c.now) {
		ch <- c.now
		return ch
	}
	c.timers = append(c.timers, schTimer{at: at, ch: ch})
	return ch
}

// Advance moves the clock forward by d and fires every timer that is due.
func (c *schClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	waiting := c.timers[:0]
	for _, timer := range c.timers {
		if timer.at.After(c.now) {
			waiting = append(waiting, timer)
			continue
		}
		timer.ch <- c.now
	}
	c.timers = waiting
}

// Pending reports how many timers wait to fire.
func (c *schClock) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

// schIDs numbers identifiers.
type schIDs struct {
	mu sync.Mutex
	n  int
}

// NewID returns the next identifier.
func (ids *schIDs) NewID() string {
	ids.mu.Lock()
	defer ids.mu.Unlock()
	ids.n++
	return fmt.Sprintf("id%03d", ids.n)
}

// schSkills serves the skills of the fixture by name, for every bot.
type schSkills struct {
	skills map[string]models.Skill
}

// Execute returns the skill, or an error that wraps berrors.ErrSkillNotFound.
func (s schSkills) Execute(_ context.Context, _ string, name string) (models.Skill, error) {
	skill, ok := s.skills[name]
	if !ok {
		return models.Skill{}, fmt.Errorf("skill %q: %w", name, berrors.ErrSkillNotFound)
	}
	return skill, nil
}

// schRunner stands in for RunBot. Each call is recorded; it answers at once unless block is set, and then it waits for
// the release channel, and for the run's context too unless ignoreCancel is set.
type schRunner struct {
	mu           sync.Mutex
	calls        []application.RunInput
	started      chan string
	block        chan struct{}
	ignoreCancel bool
	returned     chan struct{}
	output       string
	err          error
}

// newSchRunner builds a runner that answers with output.
func newSchRunner(output string) *schRunner {
	return &schRunner{started: make(chan string, 64), returned: make(chan struct{}, 64), output: output}
}

// Execute records the call and answers.
func (r *schRunner) Execute(ctx context.Context, input application.RunInput) (application.RunResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, input)
	r.mu.Unlock()
	r.started <- input.Text
	defer func() { r.returned <- struct{}{} }()
	if r.block != nil {
		if r.ignoreCancel {
			<-r.block
		} else {
			select {
			case <-r.block:
			case <-ctx.Done():
				return application.RunResult{SessionID: "sess-" + input.BotID}, ctx.Err()
			}
		}
	}
	return application.RunResult{SessionID: "sess-" + input.BotID, Text: r.output}, r.err
}

// Calls returns the recorded inputs.
func (r *schRunner) Calls() []application.RunInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]application.RunInput(nil), r.calls...)
}

// schFixture is a migrated database with two bots, the use cases and a scheduler driven by a manual clock.
type schFixture struct {
	t          *testing.T
	db         *sql.DB
	repo       *persistence.Repository
	clock      *schClock
	runner     *schRunner
	scheduler  *application.Scheduler
	deps       application.ScheduleDeps
	create     *application.CreateSchedule
	list       *application.ListSchedules
	edit       *application.EditSchedule
	pause      *application.PauseSchedule
	resume     *application.ResumeSchedule
	remove     *application.DeleteSchedule
	runNow     *application.RunScheduleNow
	stop       *application.StopExecution
	executions *application.ListExecutions
	notify     *application.Notify
	notes      *application.ListNotifications
}

// schNow is where the fixture's clock starts: Wednesday 23 December 2026 at 10:00 in Madrid.
func schNow(t *testing.T) time.Time { return scheduleNow(t) }

// newSchFixture builds the fixture. The bots alpha and beta exist; alpha is paused when pausedAlpha is set. The skill
// "triage" is a markdown skill and "probe" a script skill, both of alpha.
func newSchFixture(t *testing.T, pausedAlpha bool) *schFixture {
	t.Helper()
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	ctx := context.Background()
	provider, err := models.NewProvider("p1", "Provider", models.KindOpenAI, models.CredentialAPIKey, "https://api.example.com/v1", "sk-test")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))
	for _, id := range []string{"alpha", "beta"} {
		bot, err := models.NewBot(id, models.BotSpec{
			Name: id, Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/" + id,
			Toolsets: []models.Toolset{models.ToolCronJobs, models.ToolNotify, models.ToolSkills},
			Paused:   id == "alpha" && pausedAlpha,
		})
		require.NoError(t, err)
		require.NoError(t, repo.SaveBot(ctx, bot))
	}
	triage, err := models.NewSkill(models.SkillSpec{Name: "triage", Description: "Triage the inbox", Kind: models.SkillMarkdown, Instructions: "Sort by urgency."}, schNow(t))
	require.NoError(t, err)
	probe, err := models.NewSkill(models.SkillSpec{Name: "probe", Description: "Check the disk", Kind: models.SkillScript, Command: []string{"./probe.sh"}, InputSchema: `{"type":"object"}`}, schNow(t))
	require.NoError(t, err)

	clock := newSchClock(schNow(t))
	runner := newSchRunner("done")
	skills := schSkills{skills: map[string]models.Skill{"triage": triage, "probe": probe}}
	deps := application.ScheduleDeps{
		Schedules: repo, Bots: repo, Skills: skills, Cron: cronparser.New(), Clock: clock, IDs: &schIDs{},
	}
	scheduler := application.NewScheduler(application.SchedulerDeps{
		Schedules: repo, Bots: repo, Skills: skills, Runner: runner, Cron: cronparser.New(), Clock: clock,
		IDs: deps.IDs, MaxRunning: 4,
	})
	deps.Scheduler = scheduler
	notifyDeps := application.NotifyDeps{Notifications: repo, Bots: repo, Clock: clock, IDs: deps.IDs}
	return &schFixture{
		t: t, db: db, repo: repo, clock: clock, runner: runner, scheduler: scheduler, deps: deps,
		create: application.NewCreateSchedule(deps), list: application.NewListSchedules(deps),
		edit: application.NewEditSchedule(deps), pause: application.NewPauseSchedule(deps),
		resume: application.NewResumeSchedule(deps), remove: application.NewDeleteSchedule(deps),
		runNow: application.NewRunScheduleNow(deps), stop: application.NewStopExecution(deps),
		executions: application.NewListExecutions(deps),
		notify:     application.NewNotify(notifyDeps), notes: application.NewListNotifications(notifyDeps),
	}
}

// start runs the scheduler in a goroutine. The returned function cancels its context and waits for Run to return, and
// returns Run's error; calling it again is harmless. The test cleanup does the same.
func (f *schFixture) start() func() error {
	f.t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() { errs <- f.scheduler.Run(ctx) }()
	waitFor(f.t, "the scheduler runs", f.scheduler.Running)
	var once sync.Once
	var result error
	cancelAndWait := func() error {
		once.Do(func() {
			stop()
			result = <-errs
		})
		return result
	}
	f.t.Cleanup(func() { _ = cancelAndWait() })
	return cancelAndWait
}

// waitFor polls until the condition holds or fails the test.
func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	require.Eventually(t, condition, 5*time.Second, time.Millisecond, what)
}

// awaitTimer waits until the scheduler is sleeping on a timer, so the test can move the clock safely.
func (f *schFixture) awaitTimer() {
	f.t.Helper()
	waitFor(f.t, "the scheduler sleeps on a timer", func() bool { return f.clock.Pending() > 0 })
}

// awaitStatus waits until the schedule has an execution with the status and returns it.
func (f *schFixture) awaitStatus(botID, scheduleID string, status models.ExecutionStatus) models.Execution {
	f.t.Helper()
	var found models.Execution
	waitFor(f.t, "an execution with status "+string(status), func() bool {
		list, err := f.repo.ListExecutions(context.Background(), botID, scheduleID, 20)
		if err != nil {
			return false
		}
		for _, execution := range list {
			if execution.Status() == status {
				found = execution
				return true
			}
		}
		return false
	})
	return found
}

// oneSchedule creates a schedule for alpha and fails the test when it does not.
func (f *schFixture) oneSchedule(when string, skills ...string) models.Schedule {
	f.t.Helper()
	schedule, err := f.create.Execute(context.Background(), "alpha", application.ScheduleInput{
		Name: "Morning check", Prompt: "Check the inbox and report what is urgent.", When: when, Skills: skills,
	})
	require.NoError(f.t, err)
	return schedule
}
