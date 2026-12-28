// Package inbound holds the HTTP adapters of the cloud accounts Settings screen: htmx fragments that morph in place. Handlers
// decode the request, call the use cases and render; they hold no business logic. Every error is rendered inside its fragment.
package inbound

import (
	"context"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/cloud_accounts/application"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/cloud_accounts/presentation/components"
	"iworkflow/internal/modules/cloud_accounts/presentation/state"
)

// Flows tracks the browser sign-ins that run in the background, so a card can refresh until its sign-in ends.
type Flows interface {
	// Begin marks a sign-in of the account as started. Its URL is not known yet.
	Begin(accountID string)
	// SetURL records the URL the browser opens for a started sign-in.
	SetURL(accountID string, url string)
	// End marks the sign-in as finished, whatever its outcome.
	End(accountID string)
	// URL reports whether a sign-in of the account is pending, and its URL.
	URL(accountID string) (string, bool)
}

// Deps are the use cases and ports the handlers call.
type Deps struct {
	List     *application.ListAccounts
	Get      *application.GetAccount
	Create   *application.CreateAccount
	Connect  *application.StartConnect
	Password *application.SetExchangePassword
	Secret   *application.SetClientSecret
	Assign   *application.AssignBots
	Remove   *application.DeleteAccount
	Bots     outbound.BotCatalog
	Flows    Flows
	// Forget drops the cached client of a removed account.
	Forget func(accountID string)
}

// Handlers serves the screen. It depends on the use cases and the ports only.
type Handlers struct {
	deps Deps
}

// NewHandlers builds the handlers over the use cases.
func NewHandlers(deps Deps) *Handlers {
	return &Handlers{deps: deps}
}

// Mount registers the fragment endpoints on r.
//
//	GET  /cloud-accounts/fields                          the form fields of a kind and sign-in (?kind=&auth=)
//	POST /cloud-accounts/accounts                        add an account (form)
//	GET  /cloud-accounts/accounts/{id}                   the card of an account (?confirm=disconnect asks first, ?notice= keeps a notice)
//	POST /cloud-accounts/accounts/{id}/connect           start the browser sign-in
//	POST /cloud-accounts/accounts/{id}/password          store the password of a password account
//	POST /cloud-accounts/accounts/{id}/client-secret     store the client secret of an OAuth account
//	POST /cloud-accounts/accounts/{id}/bots              assign the bots of an account
//	POST /cloud-accounts/accounts/{id}/disconnect        remove the account and its secrets
func (h *Handlers) Mount(r chi.Router) {
	r.Get("/cloud-accounts/fields", h.fields)
	r.Post("/cloud-accounts/accounts", h.createAccount)
	r.Get("/cloud-accounts/accounts/{id}", h.showCard)
	r.Post("/cloud-accounts/accounts/{id}/connect", h.connectAccount)
	r.Post("/cloud-accounts/accounts/{id}/password", h.setPassword)
	r.Post("/cloud-accounts/accounts/{id}/client-secret", h.setClientSecret)
	r.Post("/cloud-accounts/accounts/{id}/bots", h.assignBots)
	r.Post("/cloud-accounts/accounts/{id}/disconnect", h.disconnectAccount)
}

// SettingsContent returns the section for the Settings screen. The screen calls it on every render.
func (h *Handlers) SettingsContent() func(context.Context) templ.Component {
	return func(ctx context.Context) templ.Component {
		section, err := h.buildSection(ctx, state.Section{Form: state.FieldsFor("", "", state.Entered{})})
		if err != nil {
			section.Error = err.Error()
		}
		return components.CloudAccountsSection(section)
	}
}

// fields redraws the form fields of the kind and sign-in the selects name, keeping what the user typed.
func (h *Handlers) fields(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	fields := state.FieldsFor(query.Get("kind"), query.Get("auth"), dto.EnteredFromForm(query))
	web.Render(w, r, http.StatusOK, components.CloudAccountsFields(fields))
}

// createAccount adds the account. A refused input redraws the section with the reason and what the user typed.
func (h *Handlers) createAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	form := dto.CreateFromForm(r.PostForm)
	entered := dto.EnteredFromForm(r.PostForm)
	view := state.Section{}
	account, err := h.deps.Create.Execute(ctx, form.Input)
	if err != nil {
		view.Error = err.Error()
		view.Form = state.FieldsFor(string(form.Input.Kind), string(form.Input.Auth), entered)
		h.renderSection(w, r, view)
		return
	}
	view.Notice = state.NoticeAccountAdded
	if form.Password != "" {
		if err := h.deps.Password.Execute(ctx, account.ID(), form.Password); err != nil {
			view.Error = err.Error()
		} else {
			view.Notice = state.NoticePasswordSaved
		}
	}
	view.Form = state.FieldsFor("", "", state.Entered{})
	h.renderSection(w, r, view)
}

// showCard redraws the card of an account. ?confirm=disconnect asks before the account is removed, and ?notice= keeps the notice
// the card showed when a pending card refreshes itself. A "sign-in started" notice ends with the sign-in it announces.
func (h *Handlers) showCard(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	confirm := query.Get("confirm") == "disconnect"
	notice, known := state.NoticeOf(query.Get("notice"))
	h.renderCard(w, r, chi.URLParam(r, "id"), func(card *state.Card) {
		card.Confirm = confirm
		if known && (card.Pending || notice != state.NoticeSignInStarted) {
			card.Notice = notice
		}
	})
}

// connectAccount starts the browser sign-in. The card answers with the URL the browser opens and refreshes until the sign-in
// ends. A failure is shown on the card, with no sign-in started.
func (h *Handlers) connectAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accountID := chi.URLParam(r, "id")
	h.deps.Flows.Begin(accountID)
	signInURL, err := h.deps.Connect.Execute(ctx, accountID)
	if err != nil {
		h.deps.Flows.End(accountID)
		h.renderCard(w, r, accountID, func(card *state.Card) {
			card.Error = err.Error()
		})
		return
	}
	h.deps.Flows.SetURL(accountID, signInURL)
	h.renderCard(w, r, accountID, func(card *state.Card) {
		card.Notice = state.NoticeSignInStarted
		card.OpenURL = signInURL
	})
}

// setPassword stores the password of a password account.
func (h *Handlers) setPassword(w http.ResponseWriter, r *http.Request) {
	accountID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	err := h.deps.Password.Execute(r.Context(), accountID, dto.PasswordFromForm(r.PostForm))
	h.renderCard(w, r, accountID, func(card *state.Card) {
		if err != nil {
			card.Error = err.Error()
			return
		}
		card.Notice = state.NoticePasswordSaved
	})
}

// setClientSecret stores or replaces the client secret of an OAuth account.
func (h *Handlers) setClientSecret(w http.ResponseWriter, r *http.Request) {
	accountID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	err := h.deps.Secret.Execute(r.Context(), accountID, dto.ClientSecretFromForm(r.PostForm))
	h.renderCard(w, r, accountID, func(card *state.Card) {
		if err != nil {
			card.Error = err.Error()
			return
		}
		card.Notice = state.NoticeSecretSaved
	})
}

// assignBots replaces the bots of an account.
func (h *Handlers) assignBots(w http.ResponseWriter, r *http.Request) {
	accountID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	_, err := h.deps.Assign.Execute(r.Context(), accountID, dto.BotIDsFromForm(r.PostForm))
	h.renderCard(w, r, accountID, func(card *state.Card) {
		if err != nil {
			card.Error = err.Error()
			return
		}
		card.Notice = state.NoticeBotsSaved
	})
}

// disconnectAccount removes the account, its bot assignment and its secrets. A failed secret delete leaves the account in
// place, so the removal can be tried again. The confirm button targets the section, so both outcomes redraw the section.
func (h *Handlers) disconnectAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accountID := chi.URLParam(r, "id")
	if err := h.deps.Remove.Execute(ctx, accountID); err != nil {
		h.renderSectionWithCardError(w, r, accountID, err.Error())
		return
	}
	h.deps.Flows.End(accountID)
	h.deps.Forget(accountID)
	h.renderSection(w, r, state.Section{Notice: state.NoticeDisconnected, Form: state.FieldsFor("", "", state.Entered{})})
}

// renderSection redraws the whole section, with its accounts read now.
func (h *Handlers) renderSection(w http.ResponseWriter, r *http.Request, base state.Section) {
	section, err := h.buildSection(r.Context(), base)
	if err != nil {
		section.Error = err.Error()
	}
	web.Render(w, r, http.StatusOK, components.CloudAccountsSection(section))
}

// renderSectionWithCardError redraws the whole section with the reason on the card of the account. A reason that matches no
// card of the section is shown on the section.
func (h *Handlers) renderSectionWithCardError(w http.ResponseWriter, r *http.Request, accountID string, reason string) {
	section, err := h.buildSection(r.Context(), state.Section{Form: state.FieldsFor("", "", state.Entered{})})
	if err != nil {
		section.Error = err.Error()
	}
	shown := false
	for i := range section.Accounts {
		if section.Accounts[i].ID == accountID {
			section.Accounts[i].Error = reason
			shown = true
		}
	}
	if !shown {
		section.Error = reason
	}
	web.Render(w, r, http.StatusOK, components.CloudAccountsSection(section))
}

// renderCard redraws the card of one account. An unknown account redraws the section with the reason instead.
func (h *Handlers) renderCard(w http.ResponseWriter, r *http.Request, accountID string, adjust func(*state.Card)) {
	ctx := r.Context()
	account, err := h.deps.Get.Execute(ctx, accountID)
	if err != nil {
		h.renderSection(w, r, state.Section{Error: err.Error(), Form: state.FieldsFor("", "", state.Entered{})})
		return
	}
	bots, err := h.deps.Bots.ListBots(ctx)
	if err != nil {
		h.renderSection(w, r, state.Section{Error: err.Error(), Form: state.FieldsFor("", "", state.Entered{})})
		return
	}
	card := state.CardOf(account, bots)
	h.applyPending(&card)
	adjust(&card)
	web.Render(w, r, http.StatusOK, components.CloudAccountCard(card))
}

// buildSection reads the accounts and the bots and builds the section from base.
func (h *Handlers) buildSection(ctx context.Context, base state.Section) (state.Section, error) {
	accounts, err := h.deps.List.Execute(ctx)
	if err != nil {
		return base, fmt.Errorf("list the accounts: %w", err)
	}
	bots, err := h.deps.Bots.ListBots(ctx)
	if err != nil {
		return base, fmt.Errorf("list the bots: %w", err)
	}
	base.NoBots = len(bots) == 0
	base.Accounts = make([]state.Card, 0, len(accounts))
	for _, account := range accounts {
		card := state.CardOf(account, bots)
		h.applyPending(&card)
		base.Accounts = append(base.Accounts, card)
	}
	return base, nil
}

// applyPending marks a card whose sign-in is pending: it refreshes until the sign-in ends and shows the link to the sign-in.
func (h *Handlers) applyPending(card *state.Card) {
	signInURL, pending := h.deps.Flows.URL(card.ID)
	if !pending {
		return
	}
	card.Pending = true
	card.SignInURL = signInURL
}
