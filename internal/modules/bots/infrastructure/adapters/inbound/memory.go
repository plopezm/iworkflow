//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// memoryTimeLayout is how the memory list shows when a memory last changed.
const memoryTimeLayout = "2006-01-02 15:04"

// mountMemory registers the endpoints of the memory tab of a bot. Every answer is the whole memory screen.
//
//	GET  /bots/bot/{id}/memory/screen              the list
//	GET  /bots/bot/{id}/memory/editor              the editor of a new memory (?memory= for a stored one)
//	POST /bots/bot/{id}/memory/save                save the memory; the form's memory_id makes it an update
//	POST /bots/bot/{id}/memory/{memory}/delete     delete one memory
func (h *Handlers) mountMemory(r chi.Router) {
	r.Get("/bots/bot/{id}/memory/screen", h.memoryScreenRoute)
	r.Get("/bots/bot/{id}/memory/editor", h.memoryEditor)
	r.Post("/bots/bot/{id}/memory/save", h.saveMemory)
	r.Post("/bots/bot/{id}/memory/{memory}/delete", h.deleteMemory)
}

// MemoryPage is the memory tab of one bot.
func (h *Handlers) MemoryPage(ctx context.Context, botID string) templ.Component {
	return components.Memory(h.memoryScreen(ctx, botID, state.MemoryScreen{}))
}

// MemoryTabTitle is the title of the memory tab of one bot.
func (h *Handlers) MemoryTabTitle(ctx context.Context, botID string) string {
	return components.BotMemoryTabTitle(ctx, h.botName(ctx, botID))
}

// memoryScreen loads the bot's name and its memories. A failure is shown and keeps the rest of the screen.
func (h *Handlers) memoryScreen(ctx context.Context, botID string, screen state.MemoryScreen) state.MemoryScreen {
	screen.BotID = botID
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	} else {
		screen.BotName = bot.Name()
	}
	memories, err := h.uc.ListMemories.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen.Rows = make([]state.MemoryRow, 0, len(memories))
	for _, memory := range memories {
		screen.Rows = append(screen.Rows, state.MemoryRow{
			ID:        memory.ID(),
			Content:   memory.Content(),
			UpdatedAt: memory.UpdatedAt().Local().Format(memoryTimeLayout),
		})
	}
	return screen
}

// memoryScreenRoute answers the memory list without its editor.
func (h *Handlers) memoryScreenRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.Memory(h.memoryScreen(r.Context(), botID, state.MemoryScreen{})))
}

// memoryEditor answers the list with the editor of a new memory, or of a stored one when the query names it.
func (h *Handlers) memoryEditor(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	screen := h.memoryScreen(ctx, botID, state.MemoryScreen{})
	if memoryID := r.URL.Query().Get("memory"); memoryID != "" {
		if editor, found := memoryEditorOf(screen.Rows, memoryID); found {
			screen.Editor = &editor
		} else {
			screen.Failure = berrors.ErrMemoryNotFound.Error()
		}
	} else {
		screen.Editor = &state.MemoryForm{}
	}
	web.Render(w, r, http.StatusOK, components.Memory(screen))
}

// saveMemory stores a new memory, or updates the one the form names. A refused memory keeps the editor open with its text.
func (h *Handlers) saveMemory(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	form, err := dto.DecodeMemoryForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var write application.MemoryWrite
	if form.ID == "" {
		write, err = h.uc.SaveMemory.Execute(ctx, botID, form.Content)
	} else {
		write, err = h.uc.UpdateMemory.Execute(ctx, botID, form.ID, form.Content)
	}
	var screen state.MemoryScreen
	switch {
	case err != nil:
		screen.Editor = &state.MemoryForm{ID: form.ID, Content: form.Content}
		screen.Failure = err.Error()
	case write.EmbedError != nil:
		screen.Notice = state.NoticeMemorySavedLexical
		screen.NoticeDetail = write.EmbedError.Error()
	default:
		screen.Notice = state.NoticeMemorySaved
	}
	h.renderMemoryAnswer(w, r, botID, screen)
}

// deleteMemory removes one memory of the bot and answers the list.
func (h *Handlers) deleteMemory(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	var screen state.MemoryScreen
	if err := h.uc.DeleteMemory.Execute(ctx, botID, chi.URLParam(r, "memory")); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticeMemoryDeleted
	}
	h.renderMemoryAnswer(w, r, botID, screen)
}

// renderMemoryAnswer answers a change of the memory. The bot's history is refreshed out of band only when the page names this bot
// in state.ChangesOpenHeader, which it does only while this bot's history is open: otherwise there is no target for the refresh.
func (h *Handlers) renderMemoryAnswer(w http.ResponseWriter, r *http.Request, botID string, screen state.MemoryScreen) {
	ctx := r.Context()
	refresh := r.Header.Get(state.ChangesOpenHeader) == botID
	var changes state.ChangesScreen
	if refresh {
		changes = h.changesScreen(ctx, botID, state.ChangesScreen{})
	}
	web.Render(w, r, http.StatusOK, components.MemoryAnswer(h.memoryScreen(ctx, botID, screen), changes, refresh))
}

// memoryEditorOf is the editor of a listed memory, with the text as stored.
func memoryEditorOf(rows []state.MemoryRow, memoryID string) (state.MemoryForm, bool) {
	for _, row := range rows {
		if row.ID == memoryID {
			return state.MemoryForm{ID: row.ID, Content: row.Content}, true
		}
	}
	return state.MemoryForm{}, false
}

// botName is the name of a bot for a tab title, or its id when the bot cannot be read.
func (h *Handlers) botName(ctx context.Context, botID string) string {
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	if err != nil {
		return botID
	}
	return bot.Name()
}
