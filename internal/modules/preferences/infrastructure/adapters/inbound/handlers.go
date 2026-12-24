package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/application"
	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/preferences/presentation/components"
	"iworkflow/internal/modules/preferences/presentation/state"
)

// UseCases are the application use cases the handlers call. The composition root builds them.
type UseCases struct {
	SaveLanguage             *application.SaveLanguage
	BuildNetworkAccess       *application.BuildNetworkAccess
	SaveNetworkAccess        *application.SaveNetworkAccess
	SaveListenPort           *application.SaveListenPort
	SaveListenAddress        *application.SaveListenAddress
	SaveRequireAccessToken   *application.SaveRequireAccessToken
	RegenerateAccessToken    *application.RegenerateAccessToken
	RequestServerRestart     *application.RequestServerRestart
	GetTerminalShell         *application.GetTerminalShell
	SaveTerminalShell        *application.SaveTerminalShell
	PickTerminalShell        *application.PickTerminalShell
	GetDefaultAgentMode      *application.GetDefaultAgentMode
	SaveDefaultAgentMode     *application.SaveDefaultAgentMode
	IsDefaultAgentModeChosen *application.IsDefaultAgentModeChosen
	ChooseDefaultAgentMode   *application.ChooseDefaultAgentMode
	SaveAppearance           *application.SaveAppearance
	ResetAppearance          *application.ResetAppearance
	// AgentChoice tells whether the first-run agent question is settled, so the mode prompt waits for it. Nil means
	// there is no agent question here, and the mode prompt is asked as soon as the language is chosen.
	AgentChoice AgentChoiceGate
}

// AgentChoiceGate tells whether the first-run agent question is settled: an agent is chosen, or none is installed. The
// composition root answers it from the agent settings module, so this module never imports that one.
type AgentChoiceGate interface {
	AgentQuestionSettled(ctx context.Context) (bool, error)
}

// Handlers answers the settings actions. Each action runs one use case, then renders the network
// card from fresh server state, so the card shows what was actually stored.
//
// Business errors (an invalid port, a storage failure) are shown inside the card with HTTP 200:
// htmx only swaps successful responses by default, and the dock does not change that. Malformed
// requests get 400.
type Handlers struct {
	logger   *slog.Logger
	guard    *AccessGuard
	useCases UseCases
}

// NewHandlers builds the handlers. guard is the live access guard, updated when the token changes.
func NewHandlers(logger *slog.Logger, guard *AccessGuard, useCases UseCases) *Handlers {
	return &Handlers{logger: logger, guard: guard, useCases: useCases}
}

// Routes mounts the settings endpoints under /preferences.
func (h *Handlers) Routes(r chi.Router) {
	r.Route("/preferences", func(r chi.Router) {
		r.Get("/network", h.showNetwork)
		r.Get("/network/target", h.showTarget)
		r.Post("/network", h.saveNetwork)
		r.Post("/port", h.savePort)
		r.Post("/network/address", h.saveAddress)
		r.Post("/require-token", h.saveRequireToken)
		r.Post("/token/regenerate", h.regenerateToken)
		r.Post("/restart", h.restart)
		r.Post("/language/{code}", h.saveLanguage)
		r.Get("/terminal-shell", h.showTerminalShell)
		r.Post("/terminal-shell", h.saveTerminalShell)
		r.Post("/terminal-shell/pick", h.pickTerminalShell)
		r.Post("/terminal-shell/reset", h.resetTerminalShell)
		r.Get("/agent-mode", h.showAgentMode)
		r.Post("/agent-mode", h.saveAgentMode)
		r.Get("/agent-mode/prompt", h.showAgentModePrompt)
		r.Post("/agent-mode/prompt", h.saveAgentModePrompt)
		r.Post("/appearance", h.saveAppearance)
		r.Post("/appearance/reset", h.resetAppearance)
	})
}

func (h *Handlers) showNetwork(w http.ResponseWriter, r *http.Request) {
	h.renderNetwork(w, r, nil, false)
}

// showTarget renders the link and QR code of the interface picked in the selector.
func (h *Handlers) showTarget(w http.ResponseWriter, r *http.Request) {
	view, err := h.networkView(r.Context())
	if err != nil {
		h.logger.Warn("could not read the network access state", "error", err)
		web.Render(w, r, http.StatusOK, components.NetworkTarget(nil, false))
		return
	}
	target, ok := view.SelectedTarget(r.URL.Query().Get("address"))
	if !ok {
		web.Render(w, r, http.StatusOK, components.NetworkTarget(nil, false))
		return
	}
	web.Render(w, r, http.StatusOK, components.NetworkTarget(&target, view.Access.RequireToken))
}

func (h *Handlers) saveNetwork(w http.ResponseWriter, r *http.Request) {
	enabled, err := dto.ParseBoolField(r, "enabled")
	if err != nil {
		badRequest(w, err)
		return
	}
	_, saveErr := h.useCases.SaveNetworkAccess.Execute(r.Context(), enabled)
	h.renderNetwork(w, r, saveErr, false)
}

func (h *Handlers) savePort(w http.ResponseWriter, r *http.Request) {
	port, err := dto.ParseListenPortField(r, "port")
	if err != nil {
		var invalid *domainerrors.InvalidPortError
		if !errors.As(err, &invalid) {
			badRequest(w, err)
			return
		}
		h.renderNetwork(w, r, err, false)
		return
	}
	_, saveErr := h.useCases.SaveListenPort.Execute(r.Context(), port.Port())
	h.renderNetwork(w, r, saveErr, false)
}

// saveAddress stores the address the server binds to. An address that is not valid is shown in the card.
func (h *Handlers) saveAddress(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	_, saveErr := h.useCases.SaveListenAddress.Execute(r.Context(), r.PostForm.Get("address"))
	h.renderNetwork(w, r, saveErr, false)
}

func (h *Handlers) saveRequireToken(w http.ResponseWriter, r *http.Request) {
	required, err := dto.ParseBoolField(r, "required")
	if err != nil {
		badRequest(w, err)
		return
	}
	_, saveErr := h.useCases.SaveRequireAccessToken.Execute(r.Context(), required)
	h.renderNetwork(w, r, saveErr, false)
}

// regenerateToken replaces the token. The old one stops working at once; this browser gets the new
// one in its cookie so it stays signed in, as the Rust build did.
func (h *Handlers) regenerateToken(w http.ResponseWriter, r *http.Request) {
	token, err := h.useCases.RegenerateAccessToken.Execute(r.Context())
	if err == nil {
		h.guard.SetToken(token)
		if h.guard.IsEnforcing() {
			w.Header().Add("Set-Cookie", h.guard.SessionCookie())
		}
	}
	h.renderNetwork(w, r, err, false)
}

// restart asks the process to restart. The card shows the restarting state and polls until the
// server answers again.
func (h *Handlers) restart(w http.ResponseWriter, r *http.Request) {
	h.useCases.RequestServerRestart.Execute()
	h.renderNetwork(w, r, nil, true)
}

// LanguageChangedEvent is the HX-Trigger event that tells the page a language was chosen. The client re-renders
// the shell and the open panes in the new language in place (web/static/js/language.js); the page is never reloaded,
// so the dock, its open tabs, the terminals and the task stream stay as they are.
const LanguageChangedEvent = "iw:language-changed"

// saveLanguage stores the language and makes this browser use it: the cookie is set and the page is
// announced as changed (HX-Trigger), so it is re-rendered in place. A storage failure is logged and the
// choice still applies to this browser, so the click is never lost.
func (h *Handlers) saveLanguage(w http.ResponseWriter, r *http.Request) {
	language, err := models.ParseUILanguage(chi.URLParam(r, "code"))
	if err != nil {
		badRequest(w, err)
		return
	}
	if _, saveErr := h.useCases.SaveLanguage.Execute(r.Context(), language.Code()); saveErr != nil {
		h.logger.Warn("could not save the chosen language", "error", saveErr)
	}
	w.Header().Add("Set-Cookie", languageSetCookie(language.Code()))
	w.Header().Set("HX-Trigger", LanguageChangedEvent)
	w.WriteHeader(http.StatusNoContent)
}

// renderNetwork answers with the whole card. actionErr is the failed action, if any; restarting
// marks a restart that was accepted.
func (h *Handlers) renderNetwork(w http.ResponseWriter, r *http.Request, actionErr error, restarting bool) {
	view, err := h.networkView(r.Context())
	if err != nil {
		h.logger.Warn("could not read the network access state", "error", err)
		web.Render(w, r, http.StatusOK, components.NetworkAccessError(err.Error()))
		return
	}
	if actionErr != nil {
		view = view.WithError(actionErr.Error())
	}
	if restarting {
		view = view.WithRestarting()
	}
	web.Render(w, r, http.StatusOK, components.NetworkAccessCard(view))
}

// networkView reads the card state and maps it to the view-model.
func (h *Handlers) networkView(ctx context.Context) (state.NetworkAccessView, error) {
	status, err := h.useCases.BuildNetworkAccess.Execute(ctx)
	if err != nil {
		return state.NetworkAccessView{}, err //nolint:wrapcheck // storage errors reach the card unchanged
	}
	return state.NewNetworkAccessView(toNetworkAccessDTO(status)), nil
}

func badRequest(w http.ResponseWriter, err error) {
	http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
}

func (h *Handlers) showTerminalShell(w http.ResponseWriter, r *http.Request) {
	h.renderTerminalShell(w, r, nil)
}

func (h *Handlers) saveTerminalShell(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	_, saveErr := h.useCases.SaveTerminalShell.Execute(r.Context(), r.PostForm.Get("shell"))
	h.renderTerminalShell(w, r, saveErr)
}

func (h *Handlers) resetTerminalShell(w http.ResponseWriter, r *http.Request) {
	_, saveErr := h.useCases.SaveTerminalShell.Execute(r.Context(), "")
	h.renderTerminalShell(w, r, saveErr)
}

// pickTerminalShell opens the native file dialog of the machine this server runs on and stores the choice.
func (h *Handlers) pickTerminalShell(w http.ResponseWriter, r *http.Request) {
	h.renderTerminalShell(w, r, h.useCases.PickTerminalShell.Execute(r.Context()))
}

// renderTerminalShell answers with the whole card. actionErr is the failed action, if any.
func (h *Handlers) renderTerminalShell(w http.ResponseWriter, r *http.Request, actionErr error) {
	shell, err := h.useCases.GetTerminalShell.Execute(r.Context())
	if err != nil {
		h.logger.Warn("could not read the terminal shell", "error", err)
		actionErr = err
	}
	view := state.NewTerminalShellView(shell.Path())
	if actionErr != nil {
		view = view.WithError(actionErr.Error())
	}
	web.Render(w, r, http.StatusOK, components.TerminalShellCard(view))
}

func (h *Handlers) showAgentMode(w http.ResponseWriter, r *http.Request) {
	h.renderAgentMode(w, r, nil)
}

func (h *Handlers) saveAgentMode(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	_, saveErr := h.useCases.SaveDefaultAgentMode.Execute(r.Context(), r.PostForm.Get("mode"))
	h.renderAgentMode(w, r, saveErr)
}

// showAgentModePrompt answers the first-run dialog. It is shown only once the language was chosen and no
// mode is stored in SQLite. While the agent question is open (no agent chosen and one installed) the answer is
// the waiting slot instead: it keeps the placeholder alive, so the dialog comes when the agent is chosen. Otherwise
// the body is empty, so the lazy placeholder that asked for it goes away. A failed read is logged and shows
// nothing: asking again a user who may have chosen already could overwrite the choice. The dialog comes back on a
// later load, once the read works.
func (h *Handlers) showAgentModePrompt(w http.ResponseWriter, r *http.Request) {
	if !i18n.StateFrom(r.Context()).Chosen {
		writeEmpty(w)
		return
	}
	chosen, err := h.useCases.IsDefaultAgentModeChosen.Execute(r.Context())
	if err != nil {
		h.logger.Warn("could not read whether the default agent mode was chosen", "error", err)
		writeEmpty(w)
		return
	}
	if chosen {
		writeEmpty(w)
		return
	}
	if !h.agentQuestionSettled(r.Context()) {
		web.Render(w, r, http.StatusOK, components.AgentModePromptWaiting())
		return
	}
	web.Render(w, r, http.StatusOK, components.AgentModePrompt(""))
}

// agentQuestionSettled reports whether the mode prompt may be asked: the agent is chosen or none is installed. Without
// a gate there is no agent question. A failed read counts as not settled and is logged, so the prompt waits.
func (h *Handlers) agentQuestionSettled(ctx context.Context) bool {
	if h.useCases.AgentChoice == nil {
		return true
	}
	settled, err := h.useCases.AgentChoice.AgentQuestionSettled(ctx)
	if err != nil {
		h.logger.Warn("could not read whether the agent was chosen", "error", err)
		return false
	}
	return settled
}

// saveAgentModePrompt stores the mode picked in the dialog. The answer is an empty body, which removes
// the dialog. An invalid mode re-renders the dialog with the error and stores nothing. No browser state
// is set: the stored mode is the only record of the choice. The store is one atomic insert-if-absent, so a
// mode stored meanwhile (Settings, or another tab answering at the same moment) is kept; a storage failure
// fails closed like the GET: the dialog only closes.
func (h *Handlers) saveAgentModePrompt(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	_, err := h.useCases.ChooseDefaultAgentMode.Execute(r.Context(), r.PostForm.Get("mode"))
	var invalid *domainerrors.InvalidAgentModeError
	if errors.As(err, &invalid) {
		web.Render(w, r, http.StatusOK, components.AgentModePrompt(err.Error()))
		return
	}
	if err != nil {
		h.logger.Warn("could not store the default agent mode", "error", err)
	}
	writeEmpty(w)
}

// writeEmpty answers 200 with no body. The first-run dialog and its placeholder swap themselves with
// outerHTML, so an empty answer is the contract for removing the dialog.
func writeEmpty(w http.ResponseWriter) {
	w.WriteHeader(http.StatusOK)
}

// renderAgentMode answers with the whole card read again, so a failed save shows the stored value.
func (h *Handlers) renderAgentMode(w http.ResponseWriter, r *http.Request, actionErr error) {
	mode, err := h.useCases.GetDefaultAgentMode.Execute(r.Context())
	if err != nil {
		h.logger.Warn("could not read the default agent mode", "error", err)
		actionErr = err
	}
	view := state.NewDefaultAgentModeView(mode)
	if actionErr != nil {
		view = view.WithError(actionErr.Error())
	}
	web.Render(w, r, http.StatusOK, components.DefaultAgentModeCard(view))
}
