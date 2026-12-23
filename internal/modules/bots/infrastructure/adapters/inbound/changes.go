//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Limits of the change history. A summary is the first line of the text, cut to summaryRunes; the history shows the newest
// changesLimit changes, and asks for one more to know whether there are older ones.
const (
	changeTimeLayout = "2006-01-02 15:04"
	summaryRunes     = 120
)

// mountChanges registers the endpoints of the change history of a bot. Every answer is the whole history.
//
//	GET  /bots/bot/{id}/changes/screen                the history, with no confirmation open
//	GET  /bots/bot/{id}/changes/{change}/confirm      the history with the undo of one change asked for; changes nothing
//	POST /bots/bot/{id}/changes/{change}/revert       undo one change
func (h *Handlers) mountChanges(r chi.Router) {
	r.Get("/bots/bot/{id}/changes/screen", h.changesScreenRoute)
	r.Get("/bots/bot/{id}/changes/{change}/confirm", h.confirmChange)
	r.Post("/bots/bot/{id}/changes/{change}/revert", h.revertChange)
}

// ChangesPage is the change history tab of one bot.
func (h *Handlers) ChangesPage(ctx context.Context, botID string) templ.Component {
	return components.Changes(h.changesScreen(ctx, botID, state.ChangesScreen{}))
}

// ChangesTabTitle is the title of the change history tab of one bot.
func (h *Handlers) ChangesTabTitle(ctx context.Context, botID string) string {
	return components.BotChangesTabTitle(ctx, h.botName(ctx, botID))
}

// changesScreen loads the bot's name and its newest changes. A failure to read one part is shown and keeps the rest.
func (h *Handlers) changesScreen(ctx context.Context, botID string, screen state.ChangesScreen) state.ChangesScreen {
	screen.BotID = botID
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	switch {
	case err == nil:
		screen.BotName = bot.Name()
	case botGone(err):
		screen.Problem = state.ProblemBotNotFound
	default:
		screen.Failure = firstFailure(screen.Failure, err)
	}
	changes, err := h.uc.ListChanges.Execute(ctx, botID, state.ChangesLimit+1)
	if err != nil {
		if botGone(err) {
			screen.Problem = state.ProblemBotNotFound
			return screen
		}
		screen.ListFailure = err.Error()
		return screen
	}
	if len(changes) > state.ChangesLimit {
		screen.Limited = true
		changes = changes[:state.ChangesLimit]
	}
	screen.Rows = make([]state.ChangeRow, 0, len(changes))
	for _, change := range changes {
		screen.Rows = append(screen.Rows, changeRowOf(change))
	}
	return screen
}

// changesScreenRoute answers the history without any confirmation open.
func (h *Handlers) changesScreenRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.Changes(h.changesScreen(r.Context(), botID, state.ChangesScreen{})))
}

// confirmChange answers the history with the undo of one change asked for. It changes nothing: a change that is already undone,
// or is not in the history, is explained instead of asked about.
func (h *Handlers) confirmChange(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	changeID := chi.URLParam(r, "change")
	screen := h.changesScreen(r.Context(), botID, state.ChangesScreen{})
	found := false
	for i := range screen.Rows {
		if screen.Rows[i].ID != changeID {
			continue
		}
		found = true
		if screen.Rows[i].Reverted {
			screen.Problem = state.ProblemChangeReverted
		} else {
			screen.Rows[i].Confirming = true
		}
	}
	if !found && screen.ListFailure == "" && screen.Problem == state.ProblemNone {
		screen.Problem = state.ProblemChangeNotFound
	}
	web.Render(w, r, http.StatusOK, components.Changes(screen))
}

// revertChange undoes one change through the use case, which refuses what it must (a change already undone, one a later change
// touched) and then changes nothing. The answer is the whole history with the outcome.
func (h *Handlers) revertChange(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	changeID := chi.URLParam(r, "change")
	ctx := r.Context()
	var screen state.ChangesScreen
	if _, err := h.uc.RevertChange.Execute(ctx, botID, changeID); err != nil {
		screen.Problem, screen.Failure = changeRefusal(err)
	} else {
		screen.Notice = state.NoticeChangeReverted
	}
	web.Render(w, r, http.StatusOK, components.Changes(h.changesScreen(ctx, botID, screen)))
}

// changeRefusal names the refusals the history explains itself. Any other error is shown as the use case reports it.
func changeRefusal(err error) (state.Problem, string) {
	switch {
	case errors.Is(err, berrors.ErrChangeNotFound):
		return state.ProblemChangeNotFound, ""
	case errors.Is(err, berrors.ErrChangeReverted):
		return state.ProblemChangeReverted, ""
	case errors.Is(err, berrors.ErrRevertConflict):
		return state.ProblemRevertConflict, ""
	case botGone(err):
		return state.ProblemBotNotFound, ""
	}
	return state.ProblemNone, err.Error()
}

// botGone says the bot is not in the store any more.
func botGone(err error) bool { return errors.Is(err, berrors.ErrBotNotFound) }

// changeRowOf maps one change to its row. A state that does not decode is marked unreadable, never guessed at.
func changeRowOf(change models.Change) state.ChangeRow {
	row := state.ChangeRow{
		ID:       change.ID(),
		Entity:   string(change.Entity()),
		Action:   string(change.Action()),
		Actor:    string(change.Actor()),
		At:       change.At().Local().Format(changeTimeLayout),
		Reverted: change.Reverted(),
		Reverts:  change.Reverts() != "",
		CanUndo:  !change.Reverted(),
	}
	before, beforeErr := application.DescribeChangeState(change.Entity(), change.Before())
	after, afterErr := application.DescribeChangeState(change.Entity(), change.After())
	if beforeErr != nil || afterErr != nil {
		row.Unreadable = true
	}
	row.Before = changeFields(before)
	row.After = changeFields(after)
	// A deleted entity is summed up by what it was; the others by what they are now.
	summed := after
	if change.Action() == models.ActionDelete {
		summed = before
	}
	row.Summary = summaryOf(change.Entity(), summed)
	return row
}

// summaryOf is the text a change left in its entity, shortened to its first line: the memory's text, or the skill's name.
func summaryOf(entity models.ChangeEntity, fields []application.ChangeField) string {
	key := application.FieldContent
	if entity == models.EntitySkill {
		key = application.FieldName
	}
	for _, field := range fields {
		if field.Key != key {
			continue
		}
		line, _, _ := strings.Cut(field.Value, "\n")
		if utf8.RuneCountInString(line) > summaryRunes {
			runes := []rune(line)
			return string(runes[:summaryRunes]) + "…"
		}
		return line
	}
	return ""
}

// changeFields maps the described fields of a state to the screen's fields.
func changeFields(fields []application.ChangeField) []state.ChangeField {
	mapped := make([]state.ChangeField, 0, len(fields))
	for _, field := range fields {
		mapped = append(mapped, state.ChangeField{Key: field.Key, Value: field.Value})
	}
	return mapped
}
