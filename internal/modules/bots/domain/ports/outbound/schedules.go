package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/bots/domain/models"
)

// ScheduleRepository persists schedules and their run history. Every read and write that names a bot checks the bot, so
// a schedule of one bot is never reached through another.
type ScheduleRepository interface {
	// ListSchedules returns the schedules of the bot ordered by creation; an empty botID lists every bot's. A stored row
	// that cannot be read is left out and named in the error; the readable schedules are returned with it.
	ListSchedules(ctx context.Context, botID string) ([]models.Schedule, error)
	// GetSchedule fails with ErrScheduleNotFound when the bot has no schedule with that id.
	GetSchedule(ctx context.Context, botID string, id string) (models.Schedule, error)
	// CountSchedules returns how many schedules the bot has.
	CountSchedules(ctx context.Context, botID string) (int, error)
	// SaveSchedule inserts a schedule. It fails with ErrBotNotFound when the bot does not exist.
	SaveSchedule(ctx context.Context, schedule models.Schedule) error
	// UpdateSchedule writes the content of a change, its prompt only when write.PromptChanged, and its flags, in one statement.
	// The stored prompt and flags are never read first, so a copy read earlier writes back nothing it did not change. It
	// fails with ErrScheduleNotFound.
	UpdateSchedule(ctx context.Context, schedule models.Schedule, write models.ScheduleWrite) error
	// SetSchedulePaused writes the paused state, the updated time and the flags of a pause or a resume, and nothing else. It
	// fails with ErrScheduleNotFound.
	SetSchedulePaused(ctx context.Context, botID string, id string, paused bool, now time.Time, change models.ProvenanceChange) error
	// SetScheduleProvenance applies the flag change to the bot's schedule and nothing else, in one statement. A flag the change
	// does not name keeps its stored value. It fails with ErrScheduleNotFound.
	SetScheduleProvenance(ctx context.Context, botID string, id string, change models.ProvenanceChange) error
	// SetScheduleCompleted sets only the completed flag of the bot's schedule, and nothing else: its updated time, its prompt
	// and its provenance stay as they are. It fails with ErrScheduleNotFound.
	SetScheduleCompleted(ctx context.Context, botID string, id string, completed bool) error
	// DeleteSchedule removes a schedule and its history. It fails with ErrScheduleNotFound.
	DeleteSchedule(ctx context.Context, botID string, id string) error

	// SaveExecution records a run.
	SaveExecution(ctx context.Context, execution models.Execution) error
	// UpdateExecution stores how a run ended. It fails with ErrExecutionNotFound.
	UpdateExecution(ctx context.Context, execution models.Execution) error
	// GetExecution fails with ErrExecutionNotFound when the bot has no run with that id.
	GetExecution(ctx context.Context, botID string, id string) (models.Execution, error)
	// ListExecutions returns the newest runs of the bot first, at most limit of them. An empty scheduleID lists every
	// schedule of the bot.
	ListExecutions(ctx context.Context, botID string, scheduleID string, limit int) ([]models.Execution, error)
	// FailInterruptedExecutions marks every run still running as failed with the reason, and returns how many.
	FailInterruptedExecutions(ctx context.Context, now time.Time, reason string) (int, error)
}

// NotificationRepository persists the in-app notifications of the bots.
type NotificationRepository interface {
	// SaveNotification stores a notification. It fails with ErrBotNotFound when the bot does not exist.
	SaveNotification(ctx context.Context, notification models.Notification) error
	// ListNotifications returns the newest notifications of the bot first, at most limit of them.
	ListNotifications(ctx context.Context, botID string, limit int) ([]models.Notification, error)
}

// CronParser is the port in front of the cron library. The scheduler depends on this interface only.
type CronParser interface {
	// Parse reads a five-field expression evaluated in loc. It fails for anything else, descriptors included.
	Parse(expression string, loc *time.Location) (CronSchedule, error)
	// LoadLocation resolves an IANA zone name; "Local" is the machine's zone.
	LoadLocation(name string) (*time.Location, error)
}

// CronSchedule tells when an expression fires next.
type CronSchedule interface {
	// Next returns the first firing strictly after the instant.
	Next(after time.Time) time.Time
}

// ScheduleClock gives the time and waits for it, so tests can move the scheduler through time by hand.
type ScheduleClock interface {
	// Now returns the current instant.
	Now() time.Time
	// After returns a channel that receives once the duration has passed.
	After(d time.Duration) <-chan time.Time
}
