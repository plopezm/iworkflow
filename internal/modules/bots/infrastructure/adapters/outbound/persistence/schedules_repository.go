package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

var (
	_ outbound.ScheduleRepository     = (*Repository)(nil)
	_ outbound.NotificationRepository = (*Repository)(nil)
)

// ListSchedules returns the schedules of the bot, or of every bot when botID is empty, in creation order. A row that cannot
// be read is left out and named in the error, so the readable schedules are still returned with it.
func (r *Repository) ListSchedules(ctx context.Context, botID string) ([]models.Schedule, error) {
	var rows []gen.BotSchedule
	var err error
	if botID == "" {
		rows, err = r.queries.ListAllSchedules(ctx)
	} else {
		rows, err = r.queries.ListBotSchedules(ctx, botID)
	}
	if err != nil {
		return nil, repositoryError(err)
	}
	schedules := make([]models.Schedule, 0, len(rows))
	var unreadable []error
	for _, row := range rows {
		schedule, err := toSchedule(row)
		if err != nil {
			unreadable = append(unreadable, err)
			continue
		}
		schedules = append(schedules, schedule)
	}
	return schedules, errors.Join(unreadable...)
}

// GetSchedule fails with ErrScheduleNotFound when the bot has no schedule with that id.
func (r *Repository) GetSchedule(ctx context.Context, botID string, id string) (models.Schedule, error) {
	row, err := r.queries.GetBotSchedule(ctx, gen.GetBotScheduleParams{BotID: botID, ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return models.Schedule{}, berrors.ErrScheduleNotFound
	}
	if err != nil {
		return models.Schedule{}, repositoryError(err)
	}
	return toSchedule(row)
}

// CountSchedules returns how many schedules the bot has.
func (r *Repository) CountSchedules(ctx context.Context, botID string) (int, error) {
	count, err := r.queries.CountBotSchedules(ctx, botID)
	if err != nil {
		return 0, repositoryError(err)
	}
	return int(count), nil
}

// SaveSchedule inserts a schedule. A missing bot fails with ErrBotNotFound.
func (r *Repository) SaveSchedule(ctx context.Context, schedule models.Schedule) error {
	params, err := scheduleParams(schedule)
	if err != nil {
		return err
	}
	err = r.queries.InsertSchedule(ctx, gen.InsertScheduleParams{
		ID: params.id, BotID: schedule.BotID(), Name: schedule.Name(), Prompt: schedule.Prompt(), Kind: string(schedule.Kind()),
		CronExpr: schedule.Cron(), RunAt: params.runAt, Timezone: schedule.Timezone(), Skills: params.skills,
		Paused: boolInt(schedule.Paused()), Completed: boolInt(schedule.Completed()),
		CreatedAt: formatTime(schedule.CreatedAt()), UpdatedAt: formatTime(schedule.UpdatedAt()),
		PromptByBot: boolInt(schedule.PromptByBot()), InheritsMark: boolInt(schedule.InheritsMark()),
	})
	if isForeignKey(err) {
		return berrors.ErrBotNotFound
	}
	if err != nil {
		return repositoryError(err)
	}
	return nil
}

// UpdateSchedule replaces the editable fields of a schedule of the bot. The provenance flags are left as they are stored.
func (r *Repository) UpdateSchedule(ctx context.Context, schedule models.Schedule) error {
	params, err := scheduleParams(schedule)
	if err != nil {
		return err
	}
	changed, err := r.queries.UpdateSchedule(ctx, gen.UpdateScheduleParams{
		Name: schedule.Name(), Prompt: schedule.Prompt(), Kind: string(schedule.Kind()), CronExpr: schedule.Cron(),
		RunAt: params.runAt, Timezone: schedule.Timezone(), Skills: params.skills, Paused: boolInt(schedule.Paused()),
		Completed: boolInt(schedule.Completed()), UpdatedAt: formatTime(schedule.UpdatedAt()),
		BotID: schedule.BotID(), ID: schedule.ID(),
	})
	return affected(changed, err, berrors.ErrScheduleNotFound)
}

// SetScheduleProvenance applies a flag change to the bot's schedule. A clear comes first and stands alone; the sets follow,
// so a failure in between leaves a flag set rather than cleared.
func (r *Repository) SetScheduleProvenance(ctx context.Context, botID string, id string, change models.ProvenanceChange) error {
	if change.Clear {
		changed, err := r.queries.ClearScheduleProvenance(ctx, gen.ClearScheduleProvenanceParams{BotID: botID, ID: id})
		return affected(changed, err, berrors.ErrScheduleNotFound)
	}
	if change.PromptByBot {
		changed, err := r.queries.SetSchedulePromptByBot(ctx, gen.SetSchedulePromptByBotParams{BotID: botID, ID: id})
		if err := affected(changed, err, berrors.ErrScheduleNotFound); err != nil {
			return err
		}
	}
	if change.InheritsMark {
		changed, err := r.queries.SetScheduleInheritsMark(ctx, gen.SetScheduleInheritsMarkParams{BotID: botID, ID: id})
		return affected(changed, err, berrors.ErrScheduleNotFound)
	}
	return nil
}

// SetScheduleCompleted sets the completed flag of the bot's schedule and nothing else.
func (r *Repository) SetScheduleCompleted(ctx context.Context, botID string, id string, completed bool) error {
	changed, err := r.queries.SetScheduleCompleted(ctx, gen.SetScheduleCompletedParams{Completed: boolInt(completed), BotID: botID, ID: id})
	return affected(changed, err, berrors.ErrScheduleNotFound)
}

// DeleteSchedule removes a schedule of the bot, with its history.
func (r *Repository) DeleteSchedule(ctx context.Context, botID string, id string) error {
	changed, err := r.queries.DeleteSchedule(ctx, gen.DeleteScheduleParams{BotID: botID, ID: id})
	return affected(changed, err, berrors.ErrScheduleNotFound)
}

// SaveExecution records a run. A missing bot fails with ErrBotNotFound.
func (r *Repository) SaveExecution(ctx context.Context, execution models.Execution) error {
	err := r.queries.InsertExecution(ctx, gen.InsertExecutionParams{
		ID: execution.ID(), ScheduleID: execution.ScheduleID(), BotID: execution.BotID(), Origin: string(execution.Origin()),
		Status: string(execution.Status()), StartedAt: formatTime(execution.StartedAt()), FinishedAt: formatOptionalTime(execution.FinishedAt()),
		SessionID: execution.SessionID(), Output: execution.Output(), Error: execution.Error(),
	})
	if isForeignKey(err) {
		return berrors.ErrBotNotFound
	}
	if err != nil {
		return repositoryError(err)
	}
	return nil
}

// UpdateExecution stores how a run ended.
func (r *Repository) UpdateExecution(ctx context.Context, execution models.Execution) error {
	changed, err := r.queries.UpdateExecution(ctx, gen.UpdateExecutionParams{
		Origin: string(execution.Origin()), Status: string(execution.Status()), StartedAt: formatTime(execution.StartedAt()),
		FinishedAt: formatOptionalTime(execution.FinishedAt()), SessionID: execution.SessionID(), Output: execution.Output(),
		Error: execution.Error(), BotID: execution.BotID(), ID: execution.ID(),
	})
	return affected(changed, err, berrors.ErrExecutionNotFound)
}

// GetExecution fails with ErrExecutionNotFound when the bot has no run with that id.
func (r *Repository) GetExecution(ctx context.Context, botID string, id string) (models.Execution, error) {
	row, err := r.queries.GetBotExecution(ctx, gen.GetBotExecutionParams{BotID: botID, ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return models.Execution{}, berrors.ErrExecutionNotFound
	}
	if err != nil {
		return models.Execution{}, repositoryError(err)
	}
	return toExecution(row)
}

// ListExecutions returns the newest runs first, for one schedule or for the whole bot.
func (r *Repository) ListExecutions(ctx context.Context, botID string, scheduleID string, limit int) ([]models.Execution, error) {
	var rows []gen.BotScheduleRun
	var err error
	if scheduleID == "" {
		rows, err = r.queries.ListBotExecutions(ctx, gen.ListBotExecutionsParams{BotID: botID, Limit: int64(limit)})
	} else {
		rows, err = r.queries.ListScheduleExecutions(ctx, gen.ListScheduleExecutionsParams{BotID: botID, ScheduleID: scheduleID, Limit: int64(limit)})
	}
	if err != nil {
		return nil, repositoryError(err)
	}
	executions := make([]models.Execution, 0, len(rows))
	for _, row := range rows {
		execution, err := toExecution(row)
		if err != nil {
			return nil, err
		}
		executions = append(executions, execution)
	}
	return executions, nil
}

// FailInterruptedExecutions marks every run still running as failed and returns how many there were.
func (r *Repository) FailInterruptedExecutions(ctx context.Context, now time.Time, reason string) (int, error) {
	changed, err := r.queries.FailInterruptedExecutions(ctx, gen.FailInterruptedExecutionsParams{FinishedAt: formatTime(now), Error: reason})
	if err != nil {
		return 0, repositoryError(err)
	}
	return int(changed), nil
}

// SaveNotification stores a notification. A missing bot fails with ErrBotNotFound.
func (r *Repository) SaveNotification(ctx context.Context, notification models.Notification) error {
	err := r.queries.InsertNotification(ctx, gen.InsertNotificationParams{
		ID: notification.ID(), BotID: notification.BotID(), Title: notification.Title(), Body: notification.Body(),
		CreatedAt: formatTime(notification.CreatedAt()),
	})
	if isForeignKey(err) {
		return berrors.ErrBotNotFound
	}
	if err != nil {
		return repositoryError(err)
	}
	return nil
}

// ListNotifications returns the newest notifications of the bot first.
func (r *Repository) ListNotifications(ctx context.Context, botID string, limit int) ([]models.Notification, error) {
	rows, err := r.queries.ListBotNotifications(ctx, gen.ListBotNotificationsParams{BotID: botID, Limit: int64(limit)})
	if err != nil {
		return nil, repositoryError(err)
	}
	notifications := make([]models.Notification, 0, len(rows))
	for _, row := range rows {
		createdAt, err := parseTime(row.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("%w: stored notification %s: %w", berrors.ErrRepository, row.ID, err)
		}
		notification, err := models.RestoreNotification(row.ID, row.BotID, row.Title, row.Body, createdAt)
		if err != nil {
			return nil, fmt.Errorf("%w: stored notification %s: %w", berrors.ErrRepository, row.ID, err)
		}
		notifications = append(notifications, notification)
	}
	return notifications, nil
}

// scheduleRow holds the encoded columns of a schedule that need a conversion.
type scheduleRow struct {
	id     string
	runAt  string
	skills string
}

func scheduleParams(schedule models.Schedule) (scheduleRow, error) {
	skills, err := json.Marshal(schedule.Skills())
	if err != nil {
		return scheduleRow{}, repositoryError(err)
	}
	runAt := ""
	if !schedule.RunAt().IsZero() {
		runAt = formatTime(schedule.RunAt())
	}
	return scheduleRow{id: schedule.ID(), runAt: runAt, skills: string(skills)}, nil
}

func toSchedule(row gen.BotSchedule) (models.Schedule, error) {
	var skills []string
	if err := json.Unmarshal([]byte(row.Skills), &skills); err != nil {
		return models.Schedule{}, fmt.Errorf("%w: stored schedule %s skills: %w", berrors.ErrRepository, row.ID, err)
	}
	var runAt time.Time
	if row.RunAt != "" {
		parsed, err := parseTime(row.RunAt)
		if err != nil {
			return models.Schedule{}, fmt.Errorf("%w: stored schedule %s run time: %w", berrors.ErrRepository, row.ID, err)
		}
		runAt = parsed
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("%w: stored schedule %s: %w", berrors.ErrRepository, row.ID, err)
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("%w: stored schedule %s: %w", berrors.ErrRepository, row.ID, err)
	}
	schedule, err := models.RestoreSchedule(row.ID, row.BotID, models.ScheduleSpec{
		Name: row.Name, Prompt: row.Prompt, Kind: models.ScheduleKind(row.Kind), Cron: row.CronExpr, RunAt: runAt,
		Timezone: row.Timezone, Skills: skills, Paused: row.Paused != 0,
	}, row.Completed != 0, createdAt, updatedAt)
	if err != nil {
		return models.Schedule{}, fmt.Errorf("%w: stored schedule %s: %w", berrors.ErrRepository, row.ID, err)
	}
	return schedule.WithProvenance(row.PromptByBot != 0, row.InheritsMark != 0), nil
}

func toExecution(row gen.BotScheduleRun) (models.Execution, error) {
	startedAt, err := parseTime(row.StartedAt)
	if err != nil {
		return models.Execution{}, fmt.Errorf("%w: stored run %s: %w", berrors.ErrRepository, row.ID, err)
	}
	var finishedAt time.Time
	if row.FinishedAt != "" {
		finishedAt, err = parseTime(row.FinishedAt)
		if err != nil {
			return models.Execution{}, fmt.Errorf("%w: stored run %s: %w", berrors.ErrRepository, row.ID, err)
		}
	}
	execution, err := models.RestoreExecution(row.ID, row.ScheduleID, row.BotID, models.Origin(row.Origin),
		models.ExecutionStatus(row.Status), startedAt, finishedAt, row.SessionID, row.Output, row.Error)
	if err != nil {
		return models.Execution{}, fmt.Errorf("%w: stored run %s: %w", berrors.ErrRepository, row.ID, err)
	}
	return execution, nil
}

// formatOptionalTime stores the zero instant as an empty text, the default of an open column.
func formatOptionalTime(instant time.Time) string {
	if instant.IsZero() {
		return ""
	}
	return formatTime(instant)
}
