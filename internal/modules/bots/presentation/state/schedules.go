package state

import "net/url"

// BotSchedulesPattern is the schedules tab of one bot, opened from the bot's page.
const BotSchedulesPattern = "/bots/bot/{id}/schedules"

// BotSchedulesURL is the schedules tab of one bot.
func BotSchedulesURL(id string) string { return botURL(id, "/schedules") }

// BotSchedulesScreenURL is the schedules screen of one bot without its editor.
func BotSchedulesScreenURL(id string) string { return botURL(id, "/schedules/screen") }

// BotScheduleEditorURL is the editor of one bot's schedule: a new one when scheduleID is empty.
func BotScheduleEditorURL(id string, scheduleID string) string {
	editor := botURL(id, "/schedules/editor")
	if scheduleID == "" {
		return editor
	}
	return editor + "?schedule=" + url.QueryEscape(scheduleID)
}

// BotScheduleSaveURL saves a schedule: a new one, or the one the form names.
func BotScheduleSaveURL(id string) string { return botURL(id, "/schedules/save") }

// BotScheduleActionURL is one action on a schedule: run, pause, resume or delete.
func BotScheduleActionURL(id string, scheduleID string, action string) string {
	return botURL(id, "/schedules/"+url.PathEscape(scheduleID)+"/"+action)
}

// BotLiveURL is the live part of one bot's schedules screen: its schedules and its run history. The screen polls it and
// morphs its content with the answer, so a run that ends updates its card and its history without a reload.
func BotLiveURL(id string) string { return botURL(id, "/schedules/live") }

// BotExecutionStopURL asks a run in progress to stop.
func BotExecutionStopURL(id string, executionID string) string {
	return botURL(id, "/schedules/executions/"+url.PathEscape(executionID)+"/stop")
}

// BotSchedulesHostID is the element the schedules screen is drawn in. Every action replaces it with the whole screen.
func BotSchedulesHostID(id string) string { return screenHostID("bot-schedules", id) }

// BotSchedulesStatusID is the notice place of the schedules screen. It is inside the host and keeps its place across the
// morphs, so a screen reader announces the outcome of an action when it changes.
func BotSchedulesStatusID(id string) string { return screenHostID("bot-schedules-status", id) }

// BotLiveID is the live part of one bot's schedules screen. It refreshes itself and morphs its content only.
func BotLiveID(id string) string { return screenHostID("bot-live", id) }

// Problem is a refusal the schedules screen explains in the language of the page. The handlers name the refusal; the
// components write it. Any other error is shown as the use case reports it.
type Problem string

const (
	// ProblemNone is no refusal.
	ProblemNone Problem = ""
	// ProblemScheduleNotFound means the schedule does not exist for this bot.
	ProblemScheduleNotFound Problem = "schedule_not_found"
	// ProblemScheduleRunning means the schedule already has a run in progress.
	ProblemScheduleRunning Problem = "schedule_running"
	// ProblemTooManyRuns means the scheduler already runs the most runs it allows.
	ProblemTooManyRuns Problem = "too_many_runs"
	// ProblemSchedulerStopped means the scheduler is not running, so a run cannot start.
	ProblemSchedulerStopped Problem = "scheduler_stopped"
	// ProblemBotPaused means the bot is paused, so its schedules do not run.
	ProblemBotPaused Problem = "bot_paused"
	// ProblemCompleted means a one-shot schedule already ran, so it cannot be resumed.
	ProblemCompleted Problem = "completed"
	// ProblemScheduleLimit means the bot already keeps the most schedules it may.
	ProblemScheduleLimit Problem = "schedule_limit"
	// ProblemRunNotRunning means the run is no longer in progress, so it cannot be stopped.
	ProblemRunNotRunning Problem = "run_not_running"
)

// Notices of the schedules screen.
const (
	// NoticeScheduleCreated confirms a created schedule.
	NoticeScheduleCreated Notice = "schedule_created"
	// NoticeScheduleSaved confirms a saved schedule.
	NoticeScheduleSaved Notice = "schedule_saved"
	// NoticeSchedulePaused confirms a paused schedule.
	NoticeSchedulePaused Notice = "schedule_paused"
	// NoticeScheduleResumed confirms a resumed schedule.
	NoticeScheduleResumed Notice = "schedule_resumed"
	// NoticeScheduleDeleted confirms a deleted schedule.
	NoticeScheduleDeleted Notice = "schedule_deleted"
	// NoticeRunStarted confirms a run started now; its result comes later, in the history.
	NoticeRunStarted Notice = "run_started"
	// NoticeRunStopping confirms a stop was asked; the run ends a moment later, in the history.
	NoticeRunStopping Notice = "run_stopping"
)

// ScheduleStatus is where a schedule stands.
type ScheduleStatus string

const (
	// ScheduleActive is a schedule that fires.
	ScheduleActive ScheduleStatus = "active"
	// SchedulePaused is a schedule that does not fire until it is resumed.
	SchedulePaused ScheduleStatus = "paused"
	// ScheduleCompleted is a one-shot schedule that already ran.
	ScheduleCompleted ScheduleStatus = "completed"
)

// ExecutionStatus is where a run stands, as the history shows it.
type ExecutionStatus string

const (
	// ExecutionRunning is a run in progress.
	ExecutionRunning ExecutionStatus = "running"
	// ExecutionSucceeded is a run that ended with an answer.
	ExecutionSucceeded ExecutionStatus = "succeeded"
	// ExecutionFailed is a run that ended with an error.
	ExecutionFailed ExecutionStatus = "failed"
	// ExecutionStopped is a run ended on request or by a shutdown.
	ExecutionStopped ExecutionStatus = "stopped"
	// ExecutionSkipped is a due run that did not start, with its reason.
	ExecutionSkipped ExecutionStatus = "skipped"
)

// ScheduleRow is one schedule of the list. Times are already formatted for the screen.
type ScheduleRow struct {
	ID     string
	Name   string
	Prompt string
	// Recurring is true for a cron schedule; When is then its expression, and the instant of a one-shot one otherwise.
	Recurring bool
	When      string
	Status    ScheduleStatus
	// NextRun is empty when the schedule has none (paused or completed).
	NextRun string
	// Skills are the names of the skills the schedule attaches; none is an empty list.
	Skills []string
	// Running says a run of the schedule is in progress: a second one is refused until it ends.
	Running bool
}

// SkillOption is one skill of the schedule editor and whether the schedule attaches it. Missing is set for a skill the
// schedule still names but the bot no longer has: the editor shows it, so the user can detach it.
type SkillOption struct {
	Name    string
	Checked bool
	Missing bool
}

// ScheduleForm is the editor of a schedule. An empty ID is a new schedule.
type ScheduleForm struct {
	ID     string
	Name   string
	Prompt string
	// PromptBase is the digest of the prompt the editor showed (models.PromptBase), sent back with the save.
	PromptBase string
	When       string
	Skills     []SkillOption
}

// ExecutionRow is one run of the history, newest first. Output is the start of what the run answered; OutputTruncated says
// the rest is not shown here.
type ExecutionRow struct {
	ID           string
	ScheduleName string
	// Origin is "scheduled" for a run the clock started, "manual" for one someone asked for.
	Origin     string
	Status     ExecutionStatus
	StartedAt  string
	FinishedAt string
	Error      string
	Output     string
	// OutputTruncated is set when the output is longer than the part shown.
	OutputTruncated bool
	// Stoppable says the run is in progress now, so it can be stopped.
	Stoppable bool
}

// SchedulesScreen is the schedules tab of one bot: its schedules or the editor of one, and the run history, with the outcome
// of the last action. SchedulesFailure and ExecutionsFailure say why one part could not be read; the rest still shows.
// Problem names a refusal of the last action, and Failure carries any other error of it.
type SchedulesScreen struct {
	BotID   string
	BotName string
	// BotPaused says the bot is paused: its schedules do not fire until it is resumed.
	BotPaused bool
	Rows      []ScheduleRow
	// Editor is the form of a schedule; nil shows the list and the history.
	Editor            *ScheduleForm
	Executions        []ExecutionRow
	SchedulesFailure  string
	ExecutionsFailure string
	Notice            Notice
	Problem           Problem
	Failure           string
}
