package inbound

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountSearchConsent registers the first-run dialog of the managed search instance.
func (h *Handlers) mountSearchConsent(r chi.Router) {
	r.Get(state.SearchConsentPromptPath, h.showSearchConsentPrompt)
	r.Post(state.SearchConsentPath, h.saveSearchConsent)
}

// showSearchConsentPrompt answers the first-run dialog. It is shown once the language is chosen, the earlier questions are
// settled, no search provider is saved, the managed instance is not turned off by IWF_SEARXNG, and nobody has answered. While an
// earlier question is open the answer is the waiting slot, which keeps the dialog for later. Otherwise the body is empty, so the
// placeholder that asked for it goes away. A failed read is logged and shows nothing: asking again someone who may have answered
// could overwrite the answer.
func (h *Handlers) showSearchConsentPrompt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !i18n.StateFrom(ctx).Chosen || h.uc.LocalSearch == nil || h.uc.LocalSearch.Status().Phase == outbound.LocalSearchDisabled {
		writeEmpty(w)
		return
	}
	answer, err := h.uc.GetSearchConsent.Execute(ctx)
	if err != nil {
		h.logger().Warn("could not read whether the managed search was answered", "error", err)
		writeEmpty(w)
		return
	}
	if answer.Answered {
		writeEmpty(w)
		return
	}
	saved, err := h.uc.GetWebSearch.Execute(ctx)
	if err != nil {
		h.logger().Warn("could not read whether a web search provider is saved", "error", err)
		writeEmpty(w)
		return
	}
	if saved.Configured {
		writeEmpty(w)
		return
	}
	if h.uc.FirstRunGate != nil {
		settled, err := h.uc.FirstRunGate.EarlierQuestionsSettled(ctx)
		if err != nil {
			h.logger().Warn("could not read whether the earlier first-run questions are settled", "error", err)
			web.Render(w, r, http.StatusOK, components.SearchConsentWaiting())
			return
		}
		if !settled {
			web.Render(w, r, http.StatusOK, components.SearchConsentWaiting())
			return
		}
	}
	web.Render(w, r, http.StatusOK, components.SearchConsentPrompt())
}

// saveSearchConsent stores the answer of the dialog: enabled is "1" for Install and "0" for Not now. Either answer is stored
// once; an answer stored meanwhile is kept. The response is an empty body, which removes the dialog. A storage failure is
// logged and still removes it, as the mode prompt does: the question is asked again on the next load.
func (h *Handlers) saveSearchConsent(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	var enabled bool
	switch r.PostForm.Get("enabled") {
	case "1":
		enabled = true
	case "0":
	default:
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	if _, err := h.uc.ChooseSearchConsent.Execute(r.Context(), enabled); err != nil {
		h.logger().Warn("could not store the answer to the managed search", "error", err)
	}
	writeEmpty(w)
}

// writeEmpty answers 200 with no body: the placeholder or the dialog it replaces with outerHTML goes away.
func writeEmpty(w http.ResponseWriter) {
	w.WriteHeader(http.StatusOK)
}

// logger is the logger of the handlers; the default one when none is set.
func (h *Handlers) logger() *slog.Logger {
	if h.uc.Logger != nil {
		return h.uc.Logger
	}
	return slog.Default()
}
