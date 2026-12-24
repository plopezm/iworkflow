package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Limits of the schedule listings.
const (
	defaultHistoryLimit = 20
	maxHistoryLimit     = 200
)

// ScheduleDeps are the collaborators of the schedule use cases. Scheduler is the running scheduler; the use cases wake
// it after every change and reach it to start and stop runs.
type ScheduleDeps struct {
	Schedules outbound.ScheduleRepository
	Bots      outbound.BotRepository
	Skills    SkillReader
	Cron      outbound.CronParser
	Clock     outbound.ScheduleClock
	IDs       outbound.IDGenerator
	Scheduler *Scheduler
}

// ScheduleInput is what a new schedule needs. When is the text the user wrote: a phrase or a five-field cron expression.
type ScheduleInput struct {
	Name   string
	Prompt string
	When   string
	Skills []string
}

// ScheduleEdit changes a schedule. A nil field is kept as it is. PromptBase is the digest of the prompt the editor showed
// (see models.PromptBase); when it is set, a prompt equal to that digest is not a change, so a stale copy of the prompt
// does not overwrite a prompt the bot changed meanwhile.
type ScheduleEdit struct {
	Name       *string
	Prompt     *string
	PromptBase *string
	When       *string
	Skills     *[]string
}

// ScheduleView is a schedule with the instant of its next run; zero when it has none (paused or completed).
type ScheduleView struct {
	Schedule models.Schedule
	NextRun  time.Time
}

// CreateSchedule stores a new schedule of the bot, with its timing read from the text, and wakes the scheduler.
type CreateSchedule struct{ deps ScheduleDeps }

// NewCreateSchedule builds the use case.
func NewCreateSchedule(deps ScheduleDeps) *CreateSchedule { return &CreateSchedule{deps: deps} }

// Execute fails with ErrBotNotFound, ErrScheduleLimit, or ErrInvalidSchedule when the input breaks a rule (an unreadable
// or past time, an unknown skill, an invalid expression).
func (u *CreateSchedule) Execute(ctx context.Context, botID string, input ScheduleInput) (models.Schedule, error) {
	if _, err := u.deps.Bots.GetBot(ctx, botID); err != nil {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	count, err := u.deps.Schedules.CountSchedules(ctx, botID)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	if count >= maxSchedulesPerBot {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", berrors.ErrScheduleLimit)
	}
	now := u.deps.Clock.Now()
	timing, loc, err := readWhen(u.deps, now, input.When)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	if err := checkSkills(ctx, u.deps, botID, input.Skills); err != nil {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	spec := models.ScheduleSpec{
		Name: input.Name, Prompt: input.Prompt, Kind: timing.Kind, Cron: timing.Cron, RunAt: timing.RunAt,
		Timezone: loc.String(), Skills: input.Skills,
	}
	schedule, err := models.NewSchedule(u.deps.IDs.NewID(), botID, spec, now)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	schedule = schedule.ChangedBy(scheduleAuthorOf(ctx), true)
	if err := u.deps.Schedules.SaveSchedule(ctx, schedule); err != nil {
		return models.Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	wake(u.deps)
	return schedule, nil
}

// maxSchedulesPerBot is how many schedules one bot may keep. It bounds what a bot can make itself do by creating
// schedules of its own.
const maxSchedulesPerBot = 50

// ListSchedules returns the bot's schedules with their next run, in creation order.
type ListSchedules struct{ deps ScheduleDeps }

// NewListSchedules builds the use case.
func NewListSchedules(deps ScheduleDeps) *ListSchedules { return &ListSchedules{deps: deps} }

// Execute returns the schedules of the bot.
func (u *ListSchedules) Execute(ctx context.Context, botID string) ([]ScheduleView, error) {
	schedules, err := u.deps.Schedules.ListSchedules(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	now := u.deps.Clock.Now()
	views := make([]ScheduleView, 0, len(schedules))
	for _, schedule := range schedules {
		next, err := nextRun(u.deps, schedule, now)
		if err != nil {
			return nil, fmt.Errorf("list schedules: %w", err)
		}
		views = append(views, ScheduleView{Schedule: schedule, NextRun: next})
	}
	return views, nil
}

// EditSchedule changes the fields named in the edit. A new when is read again, and a new skill list is checked.
type EditSchedule struct{ deps ScheduleDeps }

// NewEditSchedule builds the use case.
func NewEditSchedule(deps ScheduleDeps) *EditSchedule { return &EditSchedule{deps: deps} }

// Execute fails with ErrScheduleNotFound when the bot has no schedule with that id, and with ErrInvalidSchedule when the
// edit breaks a rule. A paused schedule stays paused.
func (u *EditSchedule) Execute(ctx context.Context, botID string, id string, edit ScheduleEdit) (models.Schedule, error) {
	current, err := u.deps.Schedules.GetSchedule(ctx, botID, id)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("edit schedule: %w", err)
	}
	now := u.deps.Clock.Now()
	promptChanged := edit.Prompt != nil && promptEdited(*edit.Prompt, edit.PromptBase, current.Prompt())
	spec := models.ScheduleSpec{
		Name: current.Name(), Prompt: current.Prompt(), Kind: current.Kind(), Cron: current.Cron(), RunAt: current.RunAt(),
		Timezone: current.Timezone(), Skills: current.Skills(),
	}
	if edit.Name != nil {
		spec.Name = *edit.Name
	}
	if promptChanged {
		spec.Prompt = *edit.Prompt
	}
	if edit.Skills != nil {
		if err := checkSkills(ctx, u.deps, botID, *edit.Skills); err != nil {
			return models.Schedule{}, fmt.Errorf("edit schedule: %w", err)
		}
		spec.Skills = *edit.Skills
	}
	if edit.When != nil {
		timing, loc, err := readWhen(u.deps, now, *edit.When)
		if err != nil {
			return models.Schedule{}, fmt.Errorf("edit schedule: %w", err)
		}
		spec.Kind, spec.Cron, spec.RunAt, spec.Timezone = timing.Kind, timing.Cron, timing.RunAt, loc.String()
	}
	updated, err := current.Edit(spec, now)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("edit schedule: %w", err)
	}
	author := scheduleAuthorOf(ctx)
	if err := u.deps.Schedules.UpdateSchedule(ctx, updated); err != nil {
		return models.Schedule{}, fmt.Errorf("edit schedule: %w", err)
	}
	if err := applyProvenance(ctx, u.deps, botID, id, author.Provenance(promptChanged)); err != nil {
		return models.Schedule{}, fmt.Errorf("edit schedule: %w", err)
	}
	wake(u.deps)
	return updated.ChangedBy(author, promptChanged), nil
}

// promptEdited reports whether an edit changes the prompt. A save that sends the digest of the prompt the editor showed is
// compared with that digest, so a prompt the user did not touch is not a change even when the bot changed it meanwhile. A
// save without the digest is compared with the stored prompt.
func promptEdited(submitted string, base *string, stored string) bool {
	if base != nil {
		return models.PromptBase(submitted) != *base
	}
	return !models.SamePrompt(submitted, stored)
}

// applyProvenance stores the flag change of a change, after the schedule itself is stored. A change that moves no flag
// stores nothing.
func applyProvenance(ctx context.Context, deps ScheduleDeps, botID string, id string, change models.ProvenanceChange) error {
	if change.None() {
		return nil
	}
	if err := deps.Schedules.SetScheduleProvenance(ctx, botID, id, change); err != nil {
		return fmt.Errorf("store the schedule's mark: %w", err)
	}
	return nil
}

// PauseSchedule stops a schedule from firing until it is resumed.
type PauseSchedule struct{ deps ScheduleDeps }

// NewPauseSchedule builds the use case.
func NewPauseSchedule(deps ScheduleDeps) *PauseSchedule { return &PauseSchedule{deps: deps} }

// Execute pauses the schedule.
func (u *PauseSchedule) Execute(ctx context.Context, botID string, id string) (models.Schedule, error) {
	return setPaused(ctx, u.deps, botID, id, true)
}

// ResumeSchedule lets a paused schedule fire again. A completed one-shot cannot be resumed.
type ResumeSchedule struct{ deps ScheduleDeps }

// NewResumeSchedule builds the use case.
func NewResumeSchedule(deps ScheduleDeps) *ResumeSchedule { return &ResumeSchedule{deps: deps} }

// Execute resumes the schedule. It fails with ErrScheduleCompleted for a one-shot that already ran.
func (u *ResumeSchedule) Execute(ctx context.Context, botID string, id string) (models.Schedule, error) {
	current, err := u.deps.Schedules.GetSchedule(ctx, botID, id)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("resume schedule: %w", err)
	}
	resumed, err := current.Resume(u.deps.Clock.Now())
	if err != nil {
		return models.Schedule{}, fmt.Errorf("resume schedule: %w", err)
	}
	author := scheduleAuthorOf(ctx)
	if err := u.deps.Schedules.UpdateSchedule(ctx, resumed); err != nil {
		return models.Schedule{}, fmt.Errorf("resume schedule: %w", err)
	}
	if err := applyProvenance(ctx, u.deps, botID, id, author.Provenance(false)); err != nil {
		return models.Schedule{}, fmt.Errorf("resume schedule: %w", err)
	}
	wake(u.deps)
	return resumed.ChangedBy(author, false), nil
}

// DeleteSchedule stops the schedule's runs in progress and removes the schedule with its history.
type DeleteSchedule struct{ deps ScheduleDeps }

// NewDeleteSchedule builds the use case.
func NewDeleteSchedule(deps ScheduleDeps) *DeleteSchedule { return &DeleteSchedule{deps: deps} }

// Execute deletes the schedule of the bot.
func (u *DeleteSchedule) Execute(ctx context.Context, botID string, id string) error {
	if _, err := u.deps.Schedules.GetSchedule(ctx, botID, id); err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	if u.deps.Scheduler != nil {
		u.deps.Scheduler.StopSchedule(botID, id)
	}
	if err := u.deps.Schedules.DeleteSchedule(ctx, botID, id); err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	wake(u.deps)
	return nil
}

// RunScheduleNow starts a run of the schedule at once, through the running scheduler.
type RunScheduleNow struct{ deps ScheduleDeps }

// NewRunScheduleNow builds the use case.
func NewRunScheduleNow(deps ScheduleDeps) *RunScheduleNow { return &RunScheduleNow{deps: deps} }

// Execute starts the run and returns its record. It fails with ErrScheduleNotFound, ErrBotPaused, ErrScheduleRunning,
// ErrTooManyRuns, or ErrSchedulerStopped when no scheduler runs.
func (u *RunScheduleNow) Execute(ctx context.Context, botID string, id string) (models.Execution, error) {
	// Ownership is checked first, so another bot's schedule is reported as not found whatever the scheduler is doing.
	current, err := u.deps.Schedules.GetSchedule(ctx, botID, id)
	if err != nil {
		return models.Execution{}, fmt.Errorf("run schedule now: %w", err)
	}
	// A run the bot starts from a marked conversation is marked, and so is the schedule: it is stored before the run starts,
	// so the run reads the mark back.
	author := scheduleAuthorOf(ctx)
	if marked := current.ChangedBy(author, false); marked.InheritsMark() != current.InheritsMark() {
		if err := applyProvenance(ctx, u.deps, botID, id, author.Provenance(false)); err != nil {
			return models.Execution{}, fmt.Errorf("run schedule now: %w", err)
		}
	}
	if u.deps.Scheduler == nil {
		return models.Execution{}, fmt.Errorf("run schedule now: %w", berrors.ErrSchedulerStopped)
	}
	execution, err := u.deps.Scheduler.Trigger(ctx, botID, id)
	if err != nil {
		return models.Execution{}, fmt.Errorf("run schedule now: %w", err)
	}
	return execution, nil
}

// StopExecution asks a run in progress of the bot to stop.
type StopExecution struct{ deps ScheduleDeps }

// NewStopExecution builds the use case.
func NewStopExecution(deps ScheduleDeps) *StopExecution { return &StopExecution{deps: deps} }

// Execute stops the run. It fails with ErrExecutionNotRunning when the bot has no such run in progress.
func (u *StopExecution) Execute(_ context.Context, botID string, executionID string) error {
	if u.deps.Scheduler == nil {
		return fmt.Errorf("stop execution: %w", berrors.ErrExecutionNotRunning)
	}
	if err := u.deps.Scheduler.Stop(botID, executionID); err != nil {
		return fmt.Errorf("stop execution: %w", err)
	}
	return nil
}

// ListExecutions returns the run history of the bot, or of one of its schedules, newest first.
type ListExecutions struct{ deps ScheduleDeps }

// NewListExecutions builds the use case.
func NewListExecutions(deps ScheduleDeps) *ListExecutions { return &ListExecutions{deps: deps} }

// Execute returns at most limit runs; zero means twenty, and the most is two hundred.
func (u *ListExecutions) Execute(ctx context.Context, botID string, scheduleID string, limit int) ([]models.Execution, error) {
	executions, err := u.deps.Schedules.ListExecutions(ctx, botID, scheduleID, clampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list executions: %w", err)
	}
	return executions, nil
}

func setPaused(ctx context.Context, deps ScheduleDeps, botID string, id string, paused bool) (models.Schedule, error) {
	current, err := deps.Schedules.GetSchedule(ctx, botID, id)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("pause schedule: %w", err)
	}
	author := scheduleAuthorOf(ctx)
	changed := current.Pause(deps.Clock.Now())
	if err := deps.Schedules.UpdateSchedule(ctx, changed); err != nil {
		return models.Schedule{}, fmt.Errorf("pause schedule: %w", err)
	}
	if err := applyProvenance(ctx, deps, botID, id, author.Provenance(false)); err != nil {
		return models.Schedule{}, fmt.Errorf("pause schedule: %w", err)
	}
	wake(deps)
	return changed.ChangedBy(author, false), nil
}

// readWhen turns the text of a schedule into its timing, in the zone of the clock. A cron expression is checked by the
// cron port here, and must have a firing ahead, so a refused one is never stored.
func readWhen(deps ScheduleDeps, now time.Time, text string) (models.When, *time.Location, error) {
	loc := now.Location()
	timing, err := models.ParseWhen(text, now.In(loc))
	if err != nil {
		return models.When{}, nil, fmt.Errorf("when: %w", err)
	}
	if timing.Kind == models.ScheduleRecurring {
		cronSchedule, err := deps.Cron.Parse(timing.Cron, loc)
		if err != nil {
			return models.When{}, nil, fmt.Errorf("%w: %w", berrors.ErrInvalidSchedule, err)
		}
		if cronSchedule.Next(now).IsZero() {
			return models.When{}, nil, fmt.Errorf("%w: cron %q never fires (no such day, such as 31 February)", berrors.ErrInvalidSchedule, timing.Cron)
		}
	}
	return timing, loc, nil
}

// checkSkills requires every named skill to exist for the bot.
func checkSkills(ctx context.Context, deps ScheduleDeps, botID string, names []string) error {
	if len(names) > models.MaxScheduleSkills {
		return fmt.Errorf("%w: a schedule takes at most %d skills", berrors.ErrInvalidSchedule, models.MaxScheduleSkills)
	}
	if deps.Skills == nil {
		if len(names) == 0 {
			return nil
		}
		return fmt.Errorf("%w: skills are not available", berrors.ErrInvalidSchedule)
	}
	for _, name := range names {
		if _, err := deps.Skills.Execute(ctx, botID, name); err != nil {
			if errors.Is(err, berrors.ErrSkillNotFound) {
				return fmt.Errorf("%w: skill %q does not exist for this bot", berrors.ErrInvalidSchedule, name)
			}
			return fmt.Errorf("read skill %s: %w", name, err)
		}
	}
	return nil
}

// nextRun computes when an active schedule fires next, or zero when it does not fire.
func nextRun(deps ScheduleDeps, schedule models.Schedule, now time.Time) (time.Time, error) {
	if !schedule.Active() {
		return time.Time{}, nil
	}
	if schedule.Kind() == models.ScheduleOnce {
		return schedule.RunAt(), nil
	}
	loc, err := deps.Cron.LoadLocation(schedule.Timezone())
	if err != nil {
		return time.Time{}, fmt.Errorf("time zone: %w", err)
	}
	cronSchedule, err := deps.Cron.Parse(schedule.Cron(), loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("cron expression: %w", err)
	}
	return cronSchedule.Next(now), nil
}

// ListRunsInProgress returns the runs of the bot that are in progress now, so a run can be stopped by its id.
type ListRunsInProgress struct{ deps ScheduleDeps }

// NewListRunsInProgress builds the use case.
func NewListRunsInProgress(deps ScheduleDeps) *ListRunsInProgress {
	return &ListRunsInProgress{deps: deps}
}

// Execute returns the bot's runs in progress, oldest first. It is empty when no scheduler runs.
func (u *ListRunsInProgress) Execute(_ context.Context, botID string) []RunInProgress {
	if u.deps.Scheduler == nil {
		return nil
	}
	return u.deps.Scheduler.InProgress(botID)
}

// clampLimit keeps a history limit within its bounds.
func clampLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultHistoryLimit
	case limit > maxHistoryLimit:
		return maxHistoryLimit
	}
	return limit
}

// wake tells the running scheduler about a change; without a running scheduler there is nothing to tell.
func wake(deps ScheduleDeps) {
	if deps.Scheduler != nil {
		deps.Scheduler.Wake()
	}
}
