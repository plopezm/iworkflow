// Package inbound is the HTTP adapter of the bots module; this file holds the session endpoints of the subscription providers.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// sessionView reads the CLI session of a subscription provider for its row. A failure is shown as the failed state with its
// reason, so the rest of the list still renders.
func (h *Handlers) sessionView(ctx context.Context, providerID string) state.ProviderSession {
	session, err := h.uc.SubscriptionStatus.Execute(ctx, providerID)
	return sessionState(providerID, session, err)
}

// sessionState maps the session of the use cases to the view. An error is shown as the failure of the last action.
func sessionState(providerID string, session models.SubscriptionSession, err error) state.ProviderSession {
	view := state.ProviderSession{
		ProviderID:  providerID,
		State:       string(session.State),
		URL:         session.URL,
		AcceptsCode: session.AcceptsCode,
	}
	if err != nil {
		view.State = string(models.SubscriptionFailed)
		view.Failure = err.Error()
	}
	return view
}

// providerSession answers the body of the session of a provider; the listener polls it while a sign-in runs.
func (h *Handlers) providerSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	session, err := h.uc.SubscriptionStatus.Execute(r.Context(), id)
	h.renderSession(w, r, sessionState(id, session, err))
}

// actionState answers an action. A failed action of a sign-in that still runs keeps the signing-in view, with the failure, so
// the link, the code field and the cancel stay and the poll keeps running. Any other failure is the failed state.
func (h *Handlers) actionState(ctx context.Context, id string, session models.SubscriptionSession, err error) state.ProviderSession {
	if err != nil {
		if running, statusErr := h.uc.SubscriptionStatus.Execute(ctx, id); statusErr == nil && running.State == models.SubscriptionSigningIn {
			view := sessionState(id, running, nil)
			view.Failure = err.Error()
			return view
		}
	}
	return sessionState(id, session, err)
}

// startProviderLogin signs the CLI in again: it starts the sign-in unless one runs.
func (h *Handlers) startProviderLogin(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	session, err := h.uc.StartSubscriptionLogin.Execute(r.Context(), id)
	h.renderSession(w, r, h.actionState(r.Context(), id, session, err))
}

// cancelProviderLogin ends the running sign-in.
func (h *Handlers) cancelProviderLogin(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	session, err := h.uc.CancelSubscriptionLogin.Execute(r.Context(), id)
	h.renderSession(w, r, h.actionState(r.Context(), id, session, err))
}

// submitProviderCode sends the code pasted from the browser. The code is read from the form and never rendered back.
func (h *Handlers) submitProviderCode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	session, err := h.uc.SubmitSubscriptionCode.Execute(r.Context(), id, r.PostFormValue("code"))
	h.renderSession(w, r, h.actionState(r.Context(), id, session, err))
}

// renderSession answers the body of one session: the listener keeps its place on the page and morphs this inside it.
func (h *Handlers) renderSession(w http.ResponseWriter, r *http.Request, view state.ProviderSession) {
	web.Render(w, r, http.StatusOK, components.ProviderSessionBody(view))
}
