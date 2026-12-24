//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Limits of the schedules screen. The history refreshes every few seconds, so each run carries only the start of its output;
// the whole output stays stored.
const (
	executionsLimit = 20
	outputShown     = 8 << 10
	// scheduleTimeLayout is how the schedules and the history show an instant.
	scheduleTimeLayout = "2006-01-02 15:04"
)

// mountSchedules registers the endpoints of the schedules tab of a bot. Every answer is the whole screen, except the history
// refresh, which answers with the content of the history alone.
//
//	GET  /bots/bot/{id}/schedules/screen                        the list and the history, without the editor
//	GET  /bots/bot/{id}/schedules/editor                        the editor of a new schedule (?schedule= for a stored one)
//	POST /bots/bot/{id}/schedules/save                          create the schedule, or update it when the form carries an id
//	GET  /bots/bot/{id}/schedules/live                          the schedules and the history (polled)
//	POST /bots/bot/{id}/schedules/executions/{execution}/stop   ask a run in progress to stop
//	POST /bots/bot/{id}/schedules/{schedule}/run                start a run now
//	POST /bots/bot/{id}/schedules/{schedule}/pause              pause the schedule
//	POST /bots/bot/{id}/schedules/{schedule}/resume             resume the schedule
//	POST /bots/bot/{id}/schedules/{schedule}/delete             delete the schedule with its history
func (h *Handlers) mountSchedules(r chi.Router) {
	r.Get("/bots/bot/{id}/schedules/screen", h.schedulesScreenRoute)
	r.Get("/bots/bot/{id}/schedules/editor", h.scheduleEditor)
	r.Post("/bots/bot/{id}/schedules/save", h.saveSchedule)
	r.Get("/bots/bot/{id}/schedules/live", h.liveContent)
	r.Post("/bots/bot/{id}/schedules/executions/{execution}/stop", h.stopExecution)
	r.Post("/bots/bot/{id}/schedules/{schedule}/run", h.runSchedule)
	r.Post("/bots/bot/{id}/schedules/{schedule}/pause", h.pauseSchedule)
	r.Post("/bots/bot/{id}/schedules/{schedule}/resume", h.resumeSchedule)
	r.Post("/bots/bot/{id}/schedules/{schedule}/delete", h.deleteSchedule)
}

// SchedulesPage is the schedules tab of one bot.
func (h *Handlers) SchedulesPage(ctx context.Context, botID string) templ.Component {
	return components.Schedules(h.schedulesScreen(ctx, botID, state.SchedulesScreen{}))
}

// SchedulesTabTitle is the title of the schedules tab of one bot.
func (h *Handlers) SchedulesTabTitle(ctx context.Context, botID string) string {
	return components.BotSchedulesTabTitle(ctx, h.botName(ctx, botID))
}

// schedulesScreen loads the bot and its live part. A failure to read one part is shown and keeps the rest.
func (h *Handlers) schedulesScreen(ctx context.Context, botID string, screen state.SchedulesScreen) state.SchedulesScreen {
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	} else {
		screen.BotName = bot.Name()
		screen.BotPaused = bot.Paused()
	}
	return h.liveScreen(ctx, botID, screen)
}

// liveScreen loads the schedules and the run history of the bot: what the refreshing part of the screen shows.
func (h *Handlers) liveScreen(ctx context.Context, botID string, screen state.SchedulesScreen) state.SchedulesScreen {
	screen.BotID = botID
	views, err := h.uc.Schedules.List.Execute(ctx, botID)
	if err != nil {
		screen.SchedulesFailure = err.Error()
	}
	screen.Rows = scheduleRows(views)
	h.fillHistory(ctx, botID, views, &screen)
	return screen
}

// schedulesScreenRoute answers the schedules screen without its editor.
func (h *Handlers) schedulesScreenRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.Schedules(h.schedulesScreen(r.Context(), botID, state.SchedulesScreen{})))
}

// fillHistory loads the run history and marks the schedules and runs the scheduler holds in progress. Only a run the scheduler
// holds can be stopped, so the stop follows the scheduler, not the stored status.
func (h *Handlers) fillHistory(ctx context.Context, botID string, views []application.ScheduleView, screen *state.SchedulesScreen) {
	runningSchedules := map[string]bool{}
	liveRuns := map[string]bool{}
	for _, run := range h.uc.Schedules.InProgress.Execute(ctx, botID) {
		runningSchedules[run.ScheduleID] = true
		liveRuns[run.ExecutionID] = true
	}
	for i := range screen.Rows {
		screen.Rows[i].Running = runningSchedules[screen.Rows[i].ID]
	}
	executions, err := h.uc.Schedules.Executions.Execute(ctx, botID, "", executionsLimit)
	if err != nil {
		screen.ExecutionsFailure = err.Error()
		return
	}
	names := make(map[string]string, len(views))
	for _, view := range views {
		names[view.Schedule.ID()] = view.Schedule.Name()
	}
	screen.Executions = make([]state.ExecutionRow, 0, len(executions))
	for _, execution := range executions {
		screen.Executions = append(screen.Executions, executionRow(execution, names, liveRuns[execution.ID()]))
	}
}

// liveContent answers the live part of the screen: the schedules and the history. The screen polls it and morphs its content
// with the answer, so a card shows the state a run left it in.
func (h *Handlers) liveContent(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.ScheduleLiveContent(h.liveScreen(r.Context(), botID, state.SchedulesScreen{})))
}

// scheduleEditor answers the screen with the editor of a new schedule, or of a stored one.
func (h *Handlers) scheduleEditor(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	screen := h.schedulesScreen(ctx, botID, state.SchedulesScreen{})
	form, err := h.editorOf(ctx, botID, r.URL.Query().Get("schedule"))
	if err != nil {
		screen.Problem, screen.Failure = refusal(err)
	} else {
		screen.Editor = &form
	}
	web.Render(w, r, http.StatusOK, components.Schedules(screen))
}

// editorOf builds the editor of a schedule: the stored one when id is set, a new one otherwise.
func (h *Handlers) editorOf(ctx context.Context, botID string, id string) (state.ScheduleForm, error) {
	if id == "" {
		skills, err := h.skillOptions(ctx, botID, nil)
		return state.ScheduleForm{Skills: skills}, err
	}
	views, err := h.uc.Schedules.List.Execute(ctx, botID)
	if err != nil {
		return state.ScheduleForm{}, fmt.Errorf("list schedules: %w", err)
	}
	for _, view := range views {
		schedule := view.Schedule
		if schedule.ID() != id {
			continue
		}
		skills, err := h.skillOptions(ctx, botID, schedule.Skills())
		form := state.ScheduleForm{
			ID: schedule.ID(), Name: schedule.Name(), Prompt: models.PromptShown(schedule.Prompt()),
			PromptBase: models.PromptBase(schedule.Prompt()), When: whenText(schedule), Skills: skills,
		}
		return form, err
	}
	return state.ScheduleForm{}, berrors.ErrScheduleNotFound
}

// saveSchedule creates the schedule the form describes, or updates the one it names, and answers with the screen. A refused
// save keeps the editor open with what was typed.
func (h *Handlers) saveSchedule(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	form, err := dto.DecodeScheduleForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var screen state.SchedulesScreen
	notice := state.NoticeScheduleCreated
	if form.ID == "" {
		_, err = h.uc.Schedules.Create.Execute(ctx, botID, form.Input())
	} else {
		notice = state.NoticeScheduleSaved
		err = h.editSchedule(ctx, botID, form)
	}
	if err != nil {
		editor, skillsErr := h.typedEditor(ctx, botID, form)
		screen.Editor = &editor
		screen.Problem, screen.Failure = refusal(err)
		if skillsErr != nil {
			screen.Failure = firstFailure(screen.Failure, skillsErr)
		}
	} else {
		screen.Notice = notice
	}
	web.Render(w, r, http.StatusOK, components.Schedules(h.schedulesScreen(ctx, botID, screen)))
}

// editSchedule changes the schedule the form names. The when is read again only when the form changes it, so a one-shot
// schedule that already ran keeps its instant when only its name or instruction changes.
func (h *Handlers) editSchedule(ctx context.Context, botID string, form dto.ScheduleForm) error {
	views, err := h.uc.Schedules.List.Execute(ctx, botID)
	if err != nil {
		return fmt.Errorf("list schedules: %w", err)
	}
	changedWhen := true
	for _, view := range views {
		if view.Schedule.ID() == form.ID {
			changedWhen = whenText(view.Schedule) != form.When
		}
	}
	name, prompt, skills, when := form.Name, form.Prompt, form.Skills, form.When
	edit := application.ScheduleEdit{Name: &name, Prompt: &prompt, Skills: &skills}
	if form.PromptBase != "" {
		base := form.PromptBase
		edit.PromptBase = &base
	}
	if changedWhen {
		edit.When = &when
	}
	if _, err = h.uc.Schedules.Edit.Execute(ctx, botID, form.ID, edit); err != nil {
		return fmt.Errorf("edit schedule: %w", err)
	}
	return nil
}

// typedEditor is the editor of a refused save: it keeps what was typed, with the bot's skills offered and the typed ones
// checked. The error of reading the skills is returned next to it, so the screen can show it.
func (h *Handlers) typedEditor(ctx context.Context, botID string, form dto.ScheduleForm) (state.ScheduleForm, error) {
	skills, err := h.skillOptions(ctx, botID, form.Skills)
	return state.ScheduleForm{ID: form.ID, Name: form.Name, Prompt: form.Prompt, PromptBase: form.PromptBase, When: form.When, Skills: skills}, err
}

// skillOptions lists the bot's skills with the named ones checked. A name the bot no longer has is listed too, as missing,
// so the user can detach it. When the skills cannot be read, the named ones are still listed and the error is returned.
func (h *Handlers) skillOptions(ctx context.Context, botID string, named []string) ([]state.SkillOption, error) {
	chosen := make(map[string]bool, len(named))
	for _, name := range named {
		chosen[name] = true
	}
	skills, _, err := h.uc.ListSkills.Execute(ctx, botID)
	if err != nil {
		options := make([]state.SkillOption, 0, len(named))
		for _, name := range named {
			options = append(options, state.SkillOption{Name: name, Checked: true})
		}
		return options, fmt.Errorf("list skills: %w", err)
	}
	options := make([]state.SkillOption, 0, len(skills)+len(named))
	listed := make(map[string]bool, len(skills))
	for _, skill := range skills {
		listed[skill.Name()] = true
		options = append(options, state.SkillOption{Name: skill.Name(), Checked: chosen[skill.Name()]})
	}
	for _, name := range named {
		if !listed[name] {
			listed[name] = true
			options = append(options, state.SkillOption{Name: name, Checked: true, Missing: true})
		}
	}
	return options, nil
}

// runSchedule starts a run of the schedule now.
func (h *Handlers) runSchedule(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	_, err := h.uc.Schedules.RunNow.Execute(r.Context(), botID, chi.URLParam(r, "schedule"))
	h.answerSchedules(w, r, botID, state.NoticeRunStarted, err)
}

// pauseSchedule stops the schedule from firing until it is resumed.
func (h *Handlers) pauseSchedule(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	_, err := h.uc.Schedules.Pause.Execute(r.Context(), botID, chi.URLParam(r, "schedule"))
	h.answerSchedules(w, r, botID, state.NoticeSchedulePaused, err)
}

// resumeSchedule lets a paused schedule fire again.
func (h *Handlers) resumeSchedule(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	_, err := h.uc.Schedules.Resume.Execute(r.Context(), botID, chi.URLParam(r, "schedule"))
	h.answerSchedules(w, r, botID, state.NoticeScheduleResumed, err)
}

// deleteSchedule removes the schedule with its history; its runs in progress are stopped first.
func (h *Handlers) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	err := h.uc.Schedules.Delete.Execute(r.Context(), botID, chi.URLParam(r, "schedule"))
	h.answerSchedules(w, r, botID, state.NoticeScheduleDeleted, err)
}

// stopExecution asks a run in progress to stop. The run is recorded as stopped when it ends, which the history shows.
func (h *Handlers) stopExecution(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	err := h.uc.Schedules.Stop.Execute(r.Context(), botID, chi.URLParam(r, "execution"))
	h.answerSchedules(w, r, botID, state.NoticeRunStopping, err)
}

// answerSchedules renders the screen with the outcome of one action: its notice, or why it was refused.
func (h *Handlers) answerSchedules(w http.ResponseWriter, r *http.Request, botID string, notice state.Notice, err error) {
	var screen state.SchedulesScreen
	if err != nil {
		screen.Problem, screen.Failure = refusal(err)
	} else {
		screen.Notice = notice
	}
	web.Render(w, r, http.StatusOK, components.Schedules(h.schedulesScreen(r.Context(), botID, screen)))
}

// refusal splits the error of an action into the refusal the screen explains in the page's language, and the error it shows
// as the use case reports it.
func refusal(err error) (state.Problem, string) {
	if problem := scheduleProblem(err); problem != state.ProblemNone {
		return problem, ""
	}
	return state.ProblemNone, err.Error()
}

// scheduleProblem names the refusals the schedules screen explains itself. Any other error is shown as it is.
func scheduleProblem(err error) state.Problem {
	switch {
	case errors.Is(err, berrors.ErrScheduleNotFound):
		return state.ProblemScheduleNotFound
	case errors.Is(err, berrors.ErrScheduleRunning):
		return state.ProblemScheduleRunning
	case errors.Is(err, berrors.ErrTooManyRuns):
		return state.ProblemTooManyRuns
	case errors.Is(err, berrors.ErrSchedulerStopped):
		return state.ProblemSchedulerStopped
	case errors.Is(err, berrors.ErrBotPaused):
		return state.ProblemBotPaused
	case errors.Is(err, berrors.ErrScheduleCompleted):
		return state.ProblemCompleted
	case errors.Is(err, berrors.ErrScheduleLimit):
		return state.ProblemScheduleLimit
	case errors.Is(err, berrors.ErrExecutionNotRunning):
		return state.ProblemRunNotRunning
	default:
		return state.ProblemNone
	}
}

// scheduleRows maps the schedules to the rows of the list.
func scheduleRows(views []application.ScheduleView) []state.ScheduleRow {
	rows := make([]state.ScheduleRow, 0, len(views))
	for _, view := range views {
		schedule := view.Schedule
		rows = append(rows, state.ScheduleRow{
			ID:        schedule.ID(),
			Name:      schedule.Name(),
			Prompt:    schedule.Prompt(),
			Recurring: schedule.Kind() == models.ScheduleRecurring,
			When:      whenText(schedule),
			Status:    scheduleStatus(schedule),
			NextRun:   stamp(view.NextRun),
			Skills:    schedule.Skills(),
		})
	}
	return rows
}

// scheduleStatus is where a schedule stands.
func scheduleStatus(schedule models.Schedule) state.ScheduleStatus {
	switch {
	case schedule.Completed():
		return state.ScheduleCompleted
	case schedule.Paused():
		return state.SchedulePaused
	default:
		return state.ScheduleActive
	}
}

// whenText is the timing of a schedule as the editor takes it back: its cron expression, or the local time of its one run.
func whenText(schedule models.Schedule) string {
	if schedule.Kind() == models.ScheduleRecurring {
		return schedule.Cron()
	}
	return schedule.RunAt().Local().Format(scheduleTimeLayout)
}

// executionRow maps one run to the row of the history. A schedule that is no longer listed is shown as a dash.
func executionRow(execution models.Execution, names map[string]string, stoppable bool) state.ExecutionRow {
	output, truncated := shownOutput(execution.Output())
	name := names[execution.ScheduleID()]
	if name == "" {
		name = "—"
	}
	return state.ExecutionRow{
		ID:              execution.ID(),
		ScheduleName:    name,
		Origin:          string(execution.Origin()),
		Status:          state.ExecutionStatus(execution.Status()),
		StartedAt:       stamp(execution.StartedAt()),
		FinishedAt:      stamp(execution.FinishedAt()),
		Error:           execution.Error(),
		Output:          output,
		OutputTruncated: truncated,
		Stoppable:       stoppable,
	}
}

// shownOutput is the start of an output, cut at a character boundary, and whether anything was cut.
func shownOutput(output string) (string, bool) {
	if len(output) <= outputShown {
		return output, false
	}
	cut := outputShown
	for cut > 0 && !utf8.RuneStart(output[cut]) {
		cut--
	}
	return output[:cut], true
}
