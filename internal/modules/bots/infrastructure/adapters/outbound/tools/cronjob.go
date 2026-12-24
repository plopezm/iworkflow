package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// nameCronJobManage is the one tool the bot uses to manage its schedules.
const nameCronJobManage string = "cronjob_manage"

// cronJobSchema is the JSON Schema of the cronjob_manage arguments. The action picks the operation; the other fields are
// read only by the actions named in their descriptions.
const cronJobSchema string = `{"type":"object","properties":{` +
	`"action":{"type":"string","enum":["list","create","edit","pause","resume","run_now","stop","delete"],"description":"What to do. list shows the schedules and the runs in progress with their execution_id; create needs name, prompt and when; edit changes the given fields of the schedule id; pause, resume, run_now and delete act on the schedule id; stop ends the run execution_id."},` +
	`"id":{"type":"string","description":"The schedule id (edit, pause, resume, run_now, delete)."},` +
	`"execution_id":{"type":"string","description":"The run to stop (stop). run_now and the run list name it."},` +
	`"name":{"type":"string","description":"The schedule's name (create, edit)."},` +
	`"prompt":{"type":"string","description":"What the bot does on each run (create, edit)."},` +
	`"when":{"type":"string","description":"When it runs: a five-field cron expression, or a phrase such as 'cada día a las 9:00', 'cada lunes a las 8', 'cada 15 minutos', 'en 10 minutos', 'mañana a las 9:00', 'every friday at 17:00' or '2026-12-25 10:00' (create, edit)."},` +
	`"skills":{"type":"array","items":{"type":"string"},"maxItems":10,"description":"Names of the bot's skills attached to each run (create, edit); replaces the list."}` +
	`},"required":["action"]}`

// cronJobArgs is what the model sends. Pointers mark the fields an edit may leave out.
type cronJobArgs struct {
	Action      string    `json:"action"`
	ID          string    `json:"id"`
	ExecutionID string    `json:"execution_id"`
	Name        *string   `json:"name"`
	Prompt      *string   `json:"prompt"`
	When        *string   `json:"when"`
	Skills      *[]string `json:"skills"`
}

// cronJobActions are the actions cronjob_manage accepts, for the refusal message.
const cronJobActions string = "list, create, edit, pause, resume, run_now, stop, delete"

// CronJobTools offers cronjob_manage to a bot with the cronjob_manage toolset. Every action works on the bot's own
// schedules only: the bot's id comes from the bot, never from the model.
//
// state tells whether the bot's conversation has read the web: a schedule the bot changes from there inherits the mark.
func NewCronJobTools(uc application.ScheduleUseCases, state WebState) (application.ToolProviderFunc, error) {
	if state == nil {
		return nil, errors.New("cronjob_manage needs the web state of the conversations")
	}
	return func(bot models.Bot) []outbound.Tool {
		botID := bot.ID()
		return []outbound.Tool{&botTool{
			name: nameCronJobManage,
			description: "Manage this bot's scheduled runs: list, create, edit, pause, resume, run_now, stop (a run in progress, by execution_id) and delete. " +
				"A schedule runs its prompt by itself, once or on a cron expression, with the skills attached to it. Each run's result is kept in the history.",
			toolset: models.ToolCronJobs,
			schema:  json.RawMessage(cronJobSchema),
			run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in cronJobArgs
				if err := decodeArgs(args, &in); err != nil {
					return "", cronJobError(err)
				}
				marked, err := conversationMarked(ctx, state, botID)
				if err != nil {
					return "", err
				}
				ctx = application.WithScheduleAuthor(ctx, models.ScheduleAuthor{Bot: true, Marked: marked})
				return runCronJob(ctx, uc, botID, in)
			},
		}}
	}, nil
}

// conversationMarked reports whether the conversation the call runs in has read the web. A call outside any conversation
// has no mark.
func conversationMarked(ctx context.Context, state WebState, botID string) (bool, error) {
	scope, ok := application.RunScopeOf(ctx)
	if !ok || scope.SessionID == "" {
		return false, nil
	}
	marked, err := state.Marked(ctx, botID, scope.SessionID)
	if err != nil {
		return false, fmt.Errorf("cronjob_manage: the conversation cannot be checked, nothing was changed: %w", err)
	}
	return marked, nil
}

// runCronJob performs one action and returns the text the model reads back.
func runCronJob(ctx context.Context, uc application.ScheduleUseCases, botID string, in cronJobArgs) (string, error) {
	switch in.Action {
	case "list":
		return cronJobList(ctx, uc, botID)
	case "create":
		if in.Name == nil || in.Prompt == nil {
			return "", errors.New("create needs name and prompt")
		}
		if in.When == nil || strings.TrimSpace(*in.When) == "" {
			return "", errors.New("create needs when: a cron expression or a phrase such as 'cada día a las 9:00'")
		}
		skills := []string(nil)
		if in.Skills != nil {
			skills = *in.Skills
		}
		schedule, err := uc.Create.Execute(ctx, botID, application.ScheduleInput{
			Name: *in.Name, Prompt: *in.Prompt, When: *in.When, Skills: skills,
		})
		if err != nil {
			return "", cronJobError(err)
		}
		return fmt.Sprintf("created schedule %s: %s; next run %s", schedule.ID(), describeSchedule(schedule), nextText(ctx, uc, botID, schedule.ID())), nil
	case "edit":
		id, err := requireID(in.ID)
		if err != nil {
			return "", cronJobError(err)
		}
		schedule, err := uc.Edit.Execute(ctx, botID, id, application.ScheduleEdit{
			Name: in.Name, Prompt: in.Prompt, When: in.When, Skills: in.Skills,
		})
		if err != nil {
			return "", cronJobError(err)
		}
		return fmt.Sprintf("updated schedule %s: %s", schedule.ID(), describeSchedule(schedule)), nil
	case "pause":
		id, err := requireID(in.ID)
		if err != nil {
			return "", cronJobError(err)
		}
		if _, err := uc.Pause.Execute(ctx, botID, id); err != nil {
			return "", cronJobError(err)
		}
		return "paused schedule " + id, nil
	case "resume":
		id, err := requireID(in.ID)
		if err != nil {
			return "", cronJobError(err)
		}
		if _, err := uc.Resume.Execute(ctx, botID, id); err != nil {
			return "", cronJobError(err)
		}
		return fmt.Sprintf("resumed schedule %s; next run %s", id, nextText(ctx, uc, botID, id)), nil
	case "run_now":
		id, err := requireID(in.ID)
		if err != nil {
			return "", cronJobError(err)
		}
		execution, err := uc.RunNow.Execute(ctx, botID, id)
		if err != nil {
			return "", cronJobError(err)
		}
		return fmt.Sprintf("started run %s of schedule %s; its result goes to the history", execution.ID(), id), nil
	case "stop":
		if strings.TrimSpace(in.ExecutionID) == "" {
			return "", errors.New("stop needs execution_id: the run to stop")
		}
		if err := uc.Stop.Execute(ctx, botID, in.ExecutionID); err != nil {
			return "", cronJobError(err)
		}
		return "stop requested for run " + in.ExecutionID, nil
	case "delete":
		id, err := requireID(in.ID)
		if err != nil {
			return "", cronJobError(err)
		}
		if err := uc.Delete.Execute(ctx, botID, id); err != nil {
			return "", cronJobError(err)
		}
		return "deleted schedule " + id, nil
	}
	return "", fmt.Errorf("unknown action %q: the action is one of %s", in.Action, cronJobActions)
}

// cronJobList is the list action: one line per schedule with its state and next run, then the runs in progress with the
// execution_id that stop needs.
func cronJobList(ctx context.Context, uc application.ScheduleUseCases, botID string) (string, error) {
	views, err := uc.List.Execute(ctx, botID)
	if err != nil {
		return "", cronJobError(err)
	}
	runs := uc.InProgress.Execute(ctx, botID)
	if len(views) == 0 && len(runs) == 0 {
		return "no schedules", nil
	}
	var b strings.Builder
	for _, view := range views {
		state := "active"
		switch {
		case view.Schedule.Completed():
			state = "completed"
		case view.Schedule.Paused():
			state = "paused"
		}
		next := "none"
		if !view.NextRun.IsZero() {
			next = view.NextRun.Format(time.RFC3339)
		}
		fmt.Fprintf(&b, "- %s %q [%s] %s; next run %s\n", view.Schedule.ID(), view.Schedule.Name(), state, describeSchedule(view.Schedule), next)
	}
	if len(runs) > 0 {
		b.WriteString("runs in progress (stop one with stop and its execution_id):\n")
		for _, run := range runs {
			fmt.Fprintf(&b, "- execution_id %s of schedule %s, started %s\n", run.ExecutionID, run.ScheduleID, run.StartedAt.Format(time.RFC3339))
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// describeSchedule says when a schedule runs, in its own zone.
func describeSchedule(schedule models.Schedule) string {
	if schedule.Kind() == models.ScheduleOnce {
		return "once at " + schedule.RunAt().Format(time.RFC3339)
	}
	return fmt.Sprintf("cron %q (%s)", schedule.Cron(), schedule.Timezone())
}

// nextText returns the next run of the schedule as text, or "none" when there is none. A lookup that fails is not an
// error of the action itself, so the text says it is unknown.
func nextText(ctx context.Context, uc application.ScheduleUseCases, botID string, id string) string {
	views, err := uc.List.Execute(ctx, botID)
	if err != nil {
		return "unknown"
	}
	for _, view := range views {
		if view.Schedule.ID() == id {
			if view.NextRun.IsZero() {
				return "none"
			}
			return view.NextRun.Format(time.RFC3339)
		}
	}
	return "unknown"
}

// cronJobError names the tool in the error the model reads back.
func cronJobError(err error) error {
	return fmt.Errorf("cronjob_manage: %w", err)
}

func requireID(id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", errors.New("id is required: the schedule's id from list")
	}
	return id, nil
}
