//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountWeb registers the web search endpoints and the network exceptions of a bot.
func (h *Handlers) mountWeb(r chi.Router) {
	r.Post(state.WebSavePath, h.saveWebSearch)
	r.Post(state.WebDeletePath, h.deleteWebSearch)
	r.Post("/bots/bot/{id}/exceptions/add", h.addException)
	r.Post("/bots/bot/{id}/exceptions/delete", h.deleteException)
}

// WebPage is the web search tab: the shell with the web search section open.
func (h *Handlers) WebPage(ctx context.Context) templ.Component {
	return h.sectionPage(ctx, state.SectionWeb)
}

// webScreen loads the saved configuration, without its key. A refused save keeps what was typed in the form (typed), so
// the user can correct it; the key field is never refilled.
func (h *Handlers) webScreen(ctx context.Context, screen state.WebScreen, typed *state.WebSearchForm) state.WebScreen {
	view, err := h.uc.GetWebSearch.Execute(ctx)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen.Settings = state.WebSearchForm{Configured: view.Configured, Provider: view.Provider, BaseURL: view.BaseURL, HasKey: view.HasKey}
	if typed != nil {
		screen.Settings.Provider = typed.Provider
		screen.Settings.BaseURL = typed.BaseURL
		screen.Settings.ClearKey = typed.ClearKey
	}
	return screen
}

// saveWebSearch stores the configuration and answers with the whole screen. A refused save keeps the form open.
func (h *Handlers) saveWebSearch(w http.ResponseWriter, r *http.Request) {
	form, err := dto.DecodeWebSearchForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	in := application.WebSearchInput{Provider: form.Provider, BaseURL: form.BaseURL, APIKey: form.APIKey, ClearKey: form.ClearKey}
	var screen state.WebScreen
	if err := h.uc.SaveWebSearch.Execute(ctx, in); err != nil {
		typed := state.WebSearchForm{Provider: form.Provider, BaseURL: form.BaseURL, ClearKey: form.ClearKey}
		screen = h.webScreen(ctx, state.WebScreen{Failure: err.Error()}, &typed)
	} else {
		screen = h.webScreen(ctx, state.WebScreen{Notice: state.NoticeWebSaved}, nil)
	}
	web.Render(w, r, http.StatusOK, components.WebSearch(screen))
}

// deleteWebSearch turns web search off and answers with the whole screen.
func (h *Handlers) deleteWebSearch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var screen state.WebScreen
	if err := h.uc.DeleteWebSearch.Execute(ctx); err != nil {
		screen = state.WebScreen{Failure: err.Error()}
	} else {
		screen = state.WebScreen{Notice: state.NoticeWebDeleted}
	}
	web.Render(w, r, http.StatusOK, components.WebSearch(h.webScreen(ctx, screen, nil)))
}

// exceptionRows lists the exceptions of a bot for its page. A failure to read them is returned: the page shows it instead of
// an empty list, which would read as "the bot reaches no private network".
func (h *Handlers) exceptionRows(ctx context.Context, id string) ([]state.ExceptionRow, error) {
	exceptions, err := h.uc.ListFetchExceptions.Execute(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read the network exceptions: %w", err)
	}
	rows := make([]state.ExceptionRow, 0, len(exceptions))
	for _, ex := range exceptions {
		rows = append(rows, state.ExceptionRow{Host: ex.Host, Port: ex.Port, PortText: strconv.Itoa(ex.Port)})
	}
	return rows, nil
}

// addException adds an exception to a bot and answers with the bot's page. A refused exception keeps the draft in the form.
func (h *Handlers) addException(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	form, err := dto.DecodeExceptionForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	draft := state.ExceptionRow{Host: form.Host, PortText: form.PortText}
	var view state.BotDetail
	port, ok := exceptionPort(form.PortText)
	if !ok {
		view = state.BotDetail{Failure: components.ExceptionPortInvalid(ctx), ExceptionDraft: draft}
	} else if err := h.uc.AddFetchException.Execute(ctx, id, form.Host, port); err != nil {
		view = state.BotDetail{Failure: err.Error(), ExceptionDraft: draft}
	} else {
		view = state.BotDetail{Notice: state.NoticeExceptionAdded}
	}
	web.Render(w, r, http.StatusOK, components.BotDetail(h.botDetail(ctx, id, view)))
}

// deleteException removes one exception of a bot and answers with the bot's page.
func (h *Handlers) deleteException(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	form, err := dto.DecodeExceptionForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	var view state.BotDetail
	port, ok := exceptionPort(form.PortText)
	if !ok {
		view = state.BotDetail{Failure: components.ExceptionPortInvalid(ctx)}
	} else if err := h.uc.DeleteFetchException.Execute(ctx, id, form.Host, port); err != nil {
		view = state.BotDetail{Failure: err.Error()}
	} else {
		view = state.BotDetail{Notice: state.NoticeExceptionDeleted}
	}
	web.Render(w, r, http.StatusOK, components.BotDetail(h.botDetail(ctx, id, view)))
}

// exceptionPort reads the port of an exception: empty is any port (0). It fails outside 0-65535.
func exceptionPort(text string) (int, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, true
	}
	port, err := strconv.Atoi(text)
	if err != nil || port < 0 || port > 65535 {
		return 0, false
	}
	return port, true
}
