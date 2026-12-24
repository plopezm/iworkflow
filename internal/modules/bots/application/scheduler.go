package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Limits and texts of the scheduler.
const (
	// defaultMaxRunning is how many runs may be in progress at once, across all bots.
	defaultMaxRunning = 4
	// retryEvery is how long the loop waits before it tries again after a failure it can retry.
	retryEvery = 30 * time.Second
	// maxNotes bounds the failures kept until Run returns; the oldest are dropped first.
	maxNotes = 64
	// interruptedReason is the error of a run the process was in the middle of when it stopped.
	interruptedReason = "interrupted: iworkflow stopped while the run was in progress"
	// shutdownReason is the error of a run ended because the scheduler shut down.
	shutdownReason = "stopped: iworkflow shut down while the run was in progress"
	// stopReason is the error of a run ended on request.
	stopReason = "stopped on request"
	// skippedBotPaused and skippedStillRunning explain a due run that did not start.
	skippedBotPaused    = "the bot is paused"
	skippedStillRunning = "the previous run is still running"
	skippedTooMany      = "too many runs are in progress"
)

// TurnRunner runs one turn of a bot. RunBot satisfies it.
type TurnRunner interface {
	Execute(ctx context.Context, input RunInput) (RunResult, error)
}

// SkillReader reads one skill of a bot. GetSkill satisfies it.
type SkillReader interface {
	Execute(ctx context.Context, botID string, name string) (models.Skill, error)
}

// SchedulerDeps are the collaborators of the scheduler.
type SchedulerDeps struct {
	Schedules outbound.ScheduleRepository
	Bots      outbound.BotRepository
	Skills    SkillReader
	Runner    TurnRunner
	Cron      outbound.CronParser
	Clock     outbound.ScheduleClock
	IDs       outbound.IDGenerator
	// MaxRunning caps the runs in progress across all bots. Zero means four.
	MaxRunning int
}

// Scheduler fires the schedules of the bots and runs them. It is driven by Run, which owns everything it starts: the
// clock loop, and one goroutine per run. Run returns only after every run has returned, so a stopped scheduler leaves
// nothing behind. Until Run is called, or after it returns, Trigger and StopExecution refuse.
type Scheduler struct {
	deps SchedulerDeps

	// mu guards running, done, live and failures. The loop and the runs touch them; nothing else does.
	mu       sync.Mutex
	running  bool
	done     chan struct{}
	live     map[string]*liveRun
	failures []error

	// wg counts the runs Run owns; only the loop adds to it, and Run waits on it after the loop ends.
	wg sync.WaitGroup
	// requests carries manual runs to the loop, which starts them, so every start happens in one place.
	requests chan triggerRequest
	// wake tells the loop the schedules changed.
	wake chan struct{}
	// entries is the loop's view of the active schedules; only the loop reads and writes it.
	entries map[string]*entry
	// refreshRetry is when the loop tries to read the schedules again after a failed read; zero when none is due.
	refreshRetry time.Time
}

// liveRun is a run in progress. stopped is set when someone asked for the run to stop; it is read under the lock.
type liveRun struct {
	botID      string
	scheduleID string
	cancel     context.CancelFunc
	stopped    bool
	startedAt  time.Time
	// finished is closed once the run is recorded as ended and has left the live set.
	finished chan struct{}
}

// RunInProgress is a run that has started and has not ended yet.
type RunInProgress struct {
	ExecutionID string
	ScheduleID  string
	StartedAt   time.Time
}

// entry is the loop's state for one active schedule: its next firing, and how it is computed.
type entry struct {
	schedule models.Schedule
	// cron computes the next firing of a recurring schedule; nil for a one-shot one.
	cron outbound.CronSchedule
	next time.Time
	// deferred is set on a one-shot schedule whose firing was refused (the bot is paused, the schedule is still running,
	// or the cap is reached). It stays pending and is tried again when a run ends or the schedules change.
	deferred bool
}

// refusal says why a run may not start now. The zero value means it may start.
type refusal struct {
	// reason is the text a skipped run records.
	reason string
	// err is what a manual request is refused with.
	err error
}

type triggerRequest struct {
	botID      string
	scheduleID string
	reply      chan triggerReply
}

type triggerReply struct {
	execution models.Execution
	err       error
}

// NewScheduler builds the scheduler. It does nothing until Run.
func NewScheduler(deps SchedulerDeps) *Scheduler {
	if deps.MaxRunning <= 0 {
		deps.MaxRunning = defaultMaxRunning
	}
	return &Scheduler{
		deps:     deps,
		requests: make(chan triggerRequest),
		wake:     make(chan struct{}, 1),
	}
}

// Run drives the schedules until ctx ends. Runs left in progress by an earlier process are marked failed first. When ctx
// ends, every run in progress is cancelled and Run waits for each of them to return before it returns. It fails with
// ErrSchedulerRunning if the scheduler already runs, and with the error that stops it at start. A failure while it runs
// (a schedule that cannot be read or run, a storage error) does not stop the scheduler: the schedule is retried or left
// out, and the failure is returned when Run ends.
func (s *Scheduler) Run(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return berrors.ErrSchedulerRunning
	}
	s.running = true
	s.done = make(chan struct{})
	s.live = map[string]*liveRun{}
	s.failures = nil
	s.mu.Unlock()
	s.entries = map[string]*entry{}

	loopErr := s.loop(ctx)

	s.mu.Lock()
	s.running = false
	close(s.done)
	for _, run := range s.live {
		run.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()

	s.mu.Lock()
	failures := append([]error(nil), s.failures...)
	s.mu.Unlock()
	return errors.Join(loopErr, errors.Join(failures...))
}

// Running reports whether Run is active. Trigger and Stop only work while it is.
func (s *Scheduler) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Wake tells a running scheduler that the schedules changed. It never blocks; a wake that is already pending is enough.
func (s *Scheduler) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Trigger starts a run of the schedule now. It fails with ErrScheduleNotFound, ErrBotPaused, ErrScheduleRunning or
// ErrTooManyRuns, and with ErrSchedulerStopped when Run is not active.
func (s *Scheduler) Trigger(ctx context.Context, botID string, scheduleID string) (models.Execution, error) {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return models.Execution{}, berrors.ErrSchedulerStopped
	}
	done := s.done
	s.mu.Unlock()

	reply := make(chan triggerReply, 1)
	select {
	case s.requests <- triggerRequest{botID: botID, scheduleID: scheduleID, reply: reply}:
	case <-done:
		return models.Execution{}, berrors.ErrSchedulerStopped
	case <-ctx.Done():
		return models.Execution{}, fmt.Errorf("trigger run: %w", ctx.Err())
	}
	select {
	case answer := <-reply:
		return answer.execution, answer.err
	case <-ctx.Done():
		return models.Execution{}, fmt.Errorf("trigger run: %w", ctx.Err())
	}
}

// Stop asks a run of the bot to stop. The run ends as stopped. It fails with ErrExecutionNotRunning when no such run is
// in progress for that bot.
func (s *Scheduler) Stop(botID string, executionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.live[executionID]
	if !ok || run.botID != botID {
		return berrors.ErrExecutionNotRunning
	}
	run.stopped = true
	run.cancel()
	return nil
}

// InProgress lists the runs of the bot that are in progress now, oldest first. It is empty when no run is in progress.
func (s *Scheduler) InProgress(botID string) []RunInProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	var runs []RunInProgress
	for id, run := range s.live {
		if run.botID == botID {
			runs = append(runs, RunInProgress{ExecutionID: id, ScheduleID: run.scheduleID, StartedAt: run.startedAt})
		}
	}
	sort.Slice(runs, func(i, j int) bool {
		if !runs[i].StartedAt.Equal(runs[j].StartedAt) {
			return runs[i].StartedAt.Before(runs[j].StartedAt)
		}
		return runs[i].ExecutionID < runs[j].ExecutionID
	})
	return runs
}

// StopBot asks every run of the bot in progress to stop, and waits until they have all returned or until ctx ends. A
// deleted bot's runs are stopped this way before its files are removed.
func (s *Scheduler) StopBot(ctx context.Context, botID string) error {
	s.mu.Lock()
	var finished []chan struct{}
	for _, run := range s.live {
		if run.botID == botID {
			run.stopped = true
			run.cancel()
			finished = append(finished, run.finished)
		}
	}
	s.mu.Unlock()
	for _, done := range finished {
		select {
		case <-done:
		case <-ctx.Done():
			return fmt.Errorf("stop the runs of bot %s: %w", botID, ctx.Err())
		}
	}
	return nil
}

// StopSchedule asks every run of the schedule in progress to stop, and returns how many it asked.
func (s *Scheduler) StopSchedule(botID string, scheduleID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, run := range s.live {
		if run.botID == botID && run.scheduleID == scheduleID {
			run.stopped = true
			run.cancel()
			count++
		}
	}
	return count
}

// loop is the scheduler's clock. It starts the due runs, answers manual requests, and sleeps on the clock until the next
// firing or until something changes. It returns nil when ctx ends; the only error it returns is the failure to mark the
// runs of an earlier process, which stops the scheduler before it starts.
func (s *Scheduler) loop(ctx context.Context) error {
	if _, err := s.deps.Schedules.FailInterruptedExecutions(ctx, s.deps.Clock.Now(), interruptedReason); err != nil {
		return fmt.Errorf("scheduler: mark interrupted runs: %w", err)
	}
	s.refresh(ctx)
	for {
		s.fireDue(ctx)
		var timeout <-chan time.Time
		if next, ok := s.nextWake(); ok {
			timeout = s.deps.Clock.After(next.Sub(s.deps.Clock.Now()))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-s.wake:
			s.refresh(ctx)
			s.retryDeferred()
		case <-timeout:
			s.refresh(ctx)
		case request := <-s.requests:
			execution, err := s.triggerNow(ctx, request)
			request.reply <- triggerReply{execution: execution, err: err}
		}
	}
}

// refresh reloads the active schedules. A schedule whose stored form is unchanged keeps its place in the clock; a new or
// edited one is computed again. A schedule that cannot be read or computed is noted and left out, so one bad row does not
// stop the others. When the list cannot be read at all, the clock keeps what it has and the read is tried again later.
func (s *Scheduler) refresh(ctx context.Context) {
	schedules, err := s.deps.Schedules.ListSchedules(ctx, "")
	if err != nil {
		// A read that shutdown cut short is not a failure of the scheduler: it ends with the shutdown.
		if ctx.Err() == nil {
			s.note(fmt.Errorf("scheduler: list schedules: %w", err))
		}
		if schedules == nil {
			s.refreshRetry = s.deps.Clock.Now().Add(retryEvery)
			return
		}
	}
	s.refreshRetry = time.Time{}
	now := s.deps.Clock.Now()
	active := map[string]bool{}
	for _, schedule := range schedules {
		if !schedule.Active() {
			continue
		}
		active[schedule.ID()] = true
		if current, ok := s.entries[schedule.ID()]; ok && current.schedule.UpdatedAt().Equal(schedule.UpdatedAt()) {
			continue
		}
		next, err := s.newEntry(schedule, now)
		if err != nil {
			s.note(fmt.Errorf("scheduler: schedule %s is left out: %w", schedule.ID(), err))
			delete(s.entries, schedule.ID())
			continue
		}
		s.entries[schedule.ID()] = next
	}
	for id := range s.entries {
		if !active[id] {
			delete(s.entries, id)
		}
	}
}

func (s *Scheduler) newEntry(schedule models.Schedule, now time.Time) (*entry, error) {
	if schedule.Kind() == models.ScheduleOnce {
		return &entry{schedule: schedule, next: schedule.RunAt()}, nil
	}
	loc, err := s.deps.Cron.LoadLocation(schedule.Timezone())
	if err != nil {
		return nil, fmt.Errorf("time zone: %w", err)
	}
	cronSchedule, err := s.deps.Cron.Parse(schedule.Cron(), loc)
	if err != nil {
		return nil, fmt.Errorf("cron expression: %w", err)
	}
	next := cronSchedule.Next(now)
	if next.IsZero() {
		return nil, fmt.Errorf("cron expression %q never fires", schedule.Cron())
	}
	return &entry{schedule: schedule, cron: cronSchedule, next: next}, nil
}

// fireDue starts every schedule whose firing has come. Firings are processed in time order, then by id, so the order is
// the same on every run. A one-shot schedule is completed before it starts, so a crash never runs it twice. A firing
// is consumed only once its run is recorded: a failure for one schedule is noted and that schedule is tried again later;
// the others still run.
func (s *Scheduler) fireDue(ctx context.Context) {
	now := s.deps.Clock.Now()
	// The scheduler's own copy of a schedule can be older than the stored one: a run now marks it without changing its
	// updated time. A firing therefore reads the stored schedule, and writes only the flag it changes.
	var due []*entry
	for _, e := range s.entries {
		// A zero firing means there is none; it is never due.
		if !e.next.IsZero() && !e.next.After(now) {
			due = append(due, e)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].next.Equal(due[j].next) {
			return due[i].next.Before(due[j].next)
		}
		return due[i].schedule.ID() < due[j].schedule.ID()
	})
	for _, e := range due {
		stored, err := s.deps.Schedules.GetSchedule(ctx, e.schedule.BotID(), e.schedule.ID())
		if errors.Is(err, berrors.ErrScheduleNotFound) {
			delete(s.entries, e.schedule.ID())
			continue
		}
		if err != nil {
			s.note(fmt.Errorf("scheduler: read schedule %s: %w", e.schedule.ID(), err))
			e.next = now.Add(retryEvery)
			continue
		}
		if !stored.Active() {
			delete(s.entries, e.schedule.ID())
			continue
		}
		schedule := stored
		if e.cron == nil {
			refused, err := s.refusalFor(ctx, schedule)
			if err != nil || refused.reason != "" {
				// A one-shot is not completed while it cannot run: it stays pending and is tried again later.
				if err != nil {
					s.note(err)
				}
				e.next = now.Add(retryEvery)
				e.deferred = true
				continue
			}
			if err := s.deps.Schedules.SetScheduleCompleted(ctx, schedule.BotID(), schedule.ID(), true); err != nil {
				s.note(fmt.Errorf("scheduler: complete one-shot schedule %s: %w", schedule.ID(), err))
				e.next = now.Add(retryEvery)
				continue
			}
		}
		if _, err := s.launch(ctx, schedule, models.OriginScheduled); err != nil {
			s.note(err)
			if e.cron == nil {
				// Nothing was recorded, so the one-shot is pending again, even when the run is being shut down.
				if err := s.deps.Schedules.SetScheduleCompleted(context.WithoutCancel(ctx), schedule.BotID(), schedule.ID(), false); err != nil {
					s.note(fmt.Errorf("scheduler: restore one-shot schedule %s: %w", schedule.ID(), err))
				}
			}
			e.next = now.Add(retryEvery)
			continue
		}
		if e.cron != nil {
			e.next = e.cron.Next(now)
		}
		// A one-shot has run, and a schedule with no firing left is no longer on the clock.
		if e.cron == nil || e.next.IsZero() {
			delete(s.entries, schedule.ID())
		}
	}
}

// nextFiring returns the earliest firing among the active schedules.
func (s *Scheduler) nextFiring() (time.Time, bool) {
	var next time.Time
	found := false
	for _, e := range s.entries {
		if e.next.IsZero() {
			continue
		}
		if !found || e.next.Before(next) {
			next = e.next
			found = true
		}
	}
	return next, found
}

// retryDeferred makes every deferred one-shot due at once, so it is tried as soon as the loop is woken: a run ended or
// the schedules changed, which may have made room.
func (s *Scheduler) retryDeferred() {
	now := s.deps.Clock.Now()
	for _, e := range s.entries {
		if e.deferred {
			e.next = now
		}
	}
}

// nextWake returns when the loop must wake next: the earliest firing, or the retry of a failed read if that is sooner.
func (s *Scheduler) nextWake() (time.Time, bool) {
	next, found := s.nextFiring()
	if !s.refreshRetry.IsZero() && (!found || s.refreshRetry.Before(next)) {
		next, found = s.refreshRetry, true
	}
	return next, found
}

// triggerNow answers a manual request on the loop: it finds the schedule of the bot and starts it.
func (s *Scheduler) triggerNow(ctx context.Context, request triggerRequest) (models.Execution, error) {
	schedule, err := s.deps.Schedules.GetSchedule(ctx, request.botID, request.scheduleID)
	if err != nil {
		return models.Execution{}, fmt.Errorf("read schedule: %w", err)
	}
	return s.launch(ctx, schedule, models.OriginManual)
}

// refusalFor says why a run of the schedule may not start now: the bot is paused, the schedule is still running, or the
// cap of runs is reached. It reads the bot and writes nothing. It runs on the loop only.
func (s *Scheduler) refusalFor(ctx context.Context, schedule models.Schedule) (refusal, error) {
	bot, err := s.deps.Bots.GetBot(ctx, schedule.BotID())
	if err != nil {
		return refusal{}, fmt.Errorf("scheduler: read bot: %w", err)
	}
	s.mu.Lock()
	busy := false
	for _, run := range s.live {
		if run.scheduleID == schedule.ID() {
			busy = true
		}
	}
	inFlight := len(s.live)
	s.mu.Unlock()

	switch {
	case bot.Paused():
		return refusal{reason: skippedBotPaused, err: berrors.ErrBotPaused}, nil
	case busy:
		return refusal{reason: skippedStillRunning, err: berrors.ErrScheduleRunning}, nil
	case inFlight >= s.deps.MaxRunning:
		return refusal{reason: skippedTooMany, err: berrors.ErrTooManyRuns}, nil
	}
	return refusal{}, nil
}

// launch starts a run of the schedule, or records it as skipped when it may not start. It runs on the loop only. A
// manual request that may not start is refused with the reason instead of being recorded.
func (s *Scheduler) launch(ctx context.Context, schedule models.Schedule, origin models.Origin) (models.Execution, error) {
	refused, err := s.refusalFor(ctx, schedule)
	if err != nil {
		return models.Execution{}, err
	}
	if refused.err != nil && origin == models.OriginManual {
		return models.Execution{}, refused.err
	}
	now := s.deps.Clock.Now()
	id := s.deps.IDs.NewID()
	if refused.reason != "" {
		skipped, err := models.SkippedExecution(id, schedule.ID(), schedule.BotID(), origin, now, refused.reason)
		if err != nil {
			return models.Execution{}, fmt.Errorf("scheduler: %w", err)
		}
		if err := s.deps.Schedules.SaveExecution(ctx, skipped); err != nil {
			return models.Execution{}, fmt.Errorf("scheduler: record skipped run: %w", err)
		}
		return skipped, nil
	}

	execution, err := models.NewExecution(id, schedule.ID(), schedule.BotID(), origin, now)
	if err != nil {
		return models.Execution{}, fmt.Errorf("scheduler: %w", err)
	}
	if err := s.deps.Schedules.SaveExecution(ctx, execution); err != nil {
		return models.Execution{}, fmt.Errorf("scheduler: record run: %w", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	run := &liveRun{botID: schedule.BotID(), scheduleID: schedule.ID(), cancel: cancel, startedAt: now, finished: make(chan struct{})}
	s.mu.Lock()
	s.live[id] = run
	s.mu.Unlock()
	s.wg.Add(1)
	go s.execute(runCtx, run, execution, schedule)
	return execution, nil
}

// execute is one run, owned by Run through wg. It records how the run ended, even when it was cancelled.
func (s *Scheduler) execute(ctx context.Context, run *liveRun, execution models.Execution, schedule models.Schedule) {
	defer s.wg.Done()
	defer run.cancel()
	output, sessionID, err := s.runSchedule(ctx, schedule)

	s.mu.Lock()
	stopped := run.stopped
	s.mu.Unlock()
	status, errText := models.ExecutionSucceeded, ""
	switch {
	case stopped:
		status, errText = models.ExecutionStopped, stopReason
	case ctx.Err() != nil:
		status, errText = models.ExecutionStopped, shutdownReason
	case err != nil:
		status, errText = models.ExecutionFailed, err.Error()
	}
	finished, err := execution.Finish(status, s.deps.Clock.Now(), sessionID, output, errText)
	if err != nil {
		s.note(fmt.Errorf("scheduler: finish run %s: %w", execution.ID(), err))
	} else if err := s.deps.Schedules.UpdateExecution(context.WithoutCancel(ctx), finished); err != nil && !errors.Is(err, berrors.ErrExecutionNotFound) {
		// A run whose schedule was deleted meanwhile has no history left to update; that is not a failure.
		s.note(fmt.Errorf("scheduler: store run %s: %w", execution.ID(), err))
	}
	s.mu.Lock()
	delete(s.live, execution.ID())
	s.mu.Unlock()
	// The room this run took may let a deferred one-shot start.
	s.Wake()
	close(run.finished)
}

// runSchedule builds the prompt (the schedule's text plus its skills) and runs it as a cron session of the bot.
func (s *Scheduler) runSchedule(ctx context.Context, schedule models.Schedule) (string, string, error) {
	prompt, err := s.prompt(ctx, schedule)
	if err != nil {
		return "", "", err
	}
	// The user's words are the schedule's prompt only when the user wrote it: a prompt the bot wrote seeds no address.
	instruction := ""
	if !schedule.PromptByBot() {
		instruction = schedule.Prompt()
	}
	result, err := s.deps.Runner.Execute(ctx, RunInput{
		BotID: schedule.BotID(), Text: prompt, Instruction: instruction, Marked: schedule.InheritsMark(), Kind: models.SessionCron,
	})
	if err != nil {
		return result.Text, result.SessionID, fmt.Errorf("run the bot: %w", err)
	}
	return result.Text, result.SessionID, nil
}

// prompt is the schedule's text followed by the skills attached to it. A markdown skill's instructions are included; a
// script skill is named, so the bot can run it with skill_run. A skill that no longer exists fails the run.
func (s *Scheduler) prompt(ctx context.Context, schedule models.Schedule) (string, error) {
	names := schedule.Skills()
	if len(names) == 0 {
		return schedule.Prompt(), nil
	}
	var b strings.Builder
	b.WriteString(schedule.Prompt())
	b.WriteString("\n\nSkills attached to this run:\n")
	for _, name := range names {
		skill, err := s.deps.Skills.Execute(ctx, schedule.BotID(), name)
		if err != nil {
			return "", fmt.Errorf("skill %s is not available: %w", name, err)
		}
		switch skill.Kind() {
		case models.SkillMarkdown:
			fmt.Fprintf(&b, "\n### %s: %s\n%s\n", skill.Name(), skill.Description(), skill.Instructions())
		default:
			fmt.Fprintf(&b, "\n- %s (script skill): %s. Run it with skill_run when the task needs it.\n", skill.Name(), skill.Description())
		}
	}
	return b.String(), nil
}

// note keeps an error the loop or a run cannot return on the spot; Run returns them when it ends. Only the latest
// maxNotes are kept, so a schedule that keeps failing cannot grow the list without bound.
func (s *Scheduler) note(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.failures) >= maxNotes {
		s.failures = s.failures[1:]
	}
	s.failures = append(s.failures, err)
}
