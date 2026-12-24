//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountSkills registers the endpoints of the skills tab of a bot. Every answer is the whole skills screen.
//
//	GET  /bots/bot/{id}/skills/screen              the list
//	GET  /bots/bot/{id}/skills/editor              the editor of a new markdown skill (?name= for a stored one)
//	POST /bots/bot/{id}/skills/save                save the markdown skill; the form's original names a stored one
//	POST /bots/bot/{id}/skills/{name}/delete       delete one skill, markdown or script
//
// Script skills are created and changed by the user outside this screen, so the screen never edits one. A script can be
// deleted here.
func (h *Handlers) mountSkills(r chi.Router) {
	r.Get("/bots/bot/{id}/skills/screen", h.skillsScreenRoute)
	r.Get("/bots/bot/{id}/skills/editor", h.skillEditor)
	r.Post("/bots/bot/{id}/skills/save", h.saveSkill)
	r.Post("/bots/bot/{id}/skills/{name}/delete", h.deleteSkill)
}

// SkillsPage is the skills tab of one bot.
func (h *Handlers) SkillsPage(ctx context.Context, botID string) templ.Component {
	return components.Skills(h.skillsScreen(ctx, botID, state.SkillsScreen{}))
}

// SkillsTabTitle is the title of the skills tab of one bot.
func (h *Handlers) SkillsTabTitle(ctx context.Context, botID string) string {
	return components.BotSkillsTabTitle(ctx, h.botName(ctx, botID))
}

// skillsScreen loads the bot's name and its skills. A failure is shown and keeps the rest of the screen.
func (h *Handlers) skillsScreen(ctx context.Context, botID string, screen state.SkillsScreen) state.SkillsScreen {
	screen.BotID = botID
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	} else {
		screen.BotName = bot.Name()
	}
	skills, unavailable, err := h.uc.ListSkills.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen.Unavailable = unavailable
	screen.Rows = make([]state.SkillRow, 0, len(skills))
	for _, skill := range skills {
		screen.Rows = append(screen.Rows, skillRow(skill))
	}
	return screen
}

// skillRow is one skill of the list. A script shows its command; a markdown skill shows its instructions.
func skillRow(skill models.Skill) state.SkillRow {
	row := state.SkillRow{Name: skill.Name(), Description: skill.Description(), Kind: string(skill.Kind())}
	if skill.Kind() == models.SkillScript {
		row.Command = strings.Join(skill.Command(), " ")
	} else {
		row.Instructions = skill.Instructions()
	}
	return row
}

// skillsScreenRoute answers the skills list without its editor.
func (h *Handlers) skillsScreenRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.Skills(h.skillsScreen(r.Context(), botID, state.SkillsScreen{})))
}

// skillEditor answers the list with the editor of a new markdown skill, or of a stored one. A script is refused.
func (h *Handlers) skillEditor(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	screen := h.skillsScreen(ctx, botID, state.SkillsScreen{})
	name := r.URL.Query().Get("name")
	if name == "" {
		screen.Editor = &state.SkillForm{}
		web.Render(w, r, http.StatusOK, components.Skills(screen))
		return
	}
	skill, err := h.uc.GetSkill.Execute(ctx, botID, name)
	switch {
	case err != nil:
		screen.Failure = err.Error()
	case skill.Kind() == models.SkillScript:
		screen.ScriptRefused = true
	default:
		screen.Editor = &state.SkillForm{
			Original: skill.Name(), Name: skill.Name(), Description: skill.Description(), Instructions: skill.Instructions(),
		}
	}
	web.Render(w, r, http.StatusOK, components.Skills(screen))
}

// saveSkill creates a markdown skill, or updates a stored one. A stored skill keeps its name whatever the form says, and
// a stored script is never changed here. A refused skill keeps the editor open with what was typed.
func (h *Handlers) saveSkill(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	form, err := dto.DecodeSkillForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var screen state.SkillsScreen
	if form.Original != "" {
		form.Name = form.Original
		if stored, err := h.uc.GetSkill.Execute(ctx, botID, form.Original); err == nil && stored.Kind() == models.SkillScript {
			screen.ScriptRefused = true
			web.Render(w, r, http.StatusOK, components.Skills(h.skillsScreen(ctx, botID, screen)))
			return
		}
		_, err = h.uc.UpdateSkill.Execute(ctx, botID, form.Spec())
	} else {
		_, err = h.uc.CreateSkill.Execute(ctx, botID, form.Spec())
	}
	if err != nil {
		screen.Editor = &state.SkillForm{Original: form.Original, Name: form.Name, Description: form.Description, Instructions: form.Instructions}
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticeSkillSaved
	}
	h.renderSkillsAnswer(w, r, botID, screen)
}

// renderSkillsAnswer answers a change of the skills. The bot's history is refreshed out of band only when the page names this bot
// in state.ChangesOpenHeader, which it does only while this bot's history is open: otherwise there is no target for the refresh.
func (h *Handlers) renderSkillsAnswer(w http.ResponseWriter, r *http.Request, botID string, screen state.SkillsScreen) {
	ctx := r.Context()
	refresh := r.Header.Get(state.ChangesOpenHeader) == botID
	var changes state.ChangesScreen
	if refresh {
		changes = h.changesScreen(ctx, botID, state.ChangesScreen{})
	}
	web.Render(w, r, http.StatusOK, components.SkillsAnswer(h.skillsScreen(ctx, botID, screen), changes, refresh))
}

// deleteSkill removes one skill of the bot and answers the list.
func (h *Handlers) deleteSkill(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	var screen state.SkillsScreen
	if err := h.uc.DeleteSkill.Execute(ctx, botID, chi.URLParam(r, "name")); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticeSkillDeleted
	}
	h.renderSkillsAnswer(w, r, botID, screen)
}
