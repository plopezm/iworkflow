package inbound

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/presentation/components"
)

// mountSubscriptionSessions mounts the sign-in control of the runtimes with a subscription. Without sessions there is none.
func (h *Handlers) mountSubscriptionSessions(r chi.Router) {
	if h.sessions == nil {
		return
	}
	r.Get(components.SubscriptionSessionPathPattern, h.subscriptionSession)
	r.Post(components.SubscriptionSessionPathPattern+"/login", h.subscriptionLogin)
	r.Post(components.SubscriptionSessionPathPattern+"/cancel", h.subscriptionCancel)
	r.Post(components.SubscriptionSessionPathPattern+"/code", h.subscriptionCode)
}

// subscriptionRuntime reads the runtime of the route. Only a runtime with a subscription has a sign-in.
func subscriptionRuntime(r *http.Request) (models.AgentRuntime, bool) {
	runtime, err := models.ParseAgentRuntime(chi.URLParam(r, "runtime"))
	if err != nil || !runtime.HasSubscriptionLogin() {
		return "", false
	}
	return runtime, true
}

// subscriptionSession answers the state of the sign-in of the runtime.
func (h *Handlers) subscriptionSession(w http.ResponseWriter, r *http.Request) {
	runtime, ok := subscriptionRuntime(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	view := h.subscriptionView(r.Context(), runtime, nil)
	web.Render(w, r, http.StatusOK, components.SubscriptionSessionBody(view)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// subscriptionLogin starts the sign-in of the runtime, and answers its state.
func (h *Handlers) subscriptionLogin(w http.ResponseWriter, r *http.Request) {
	h.subscriptionAction(w, r, func(ctx context.Context, runtime models.AgentRuntime) error {
		return h.sessions.Start(ctx, runtime)
	})
}

// subscriptionCancel ends the sign-in of the runtime, and answers its state.
func (h *Handlers) subscriptionCancel(w http.ResponseWriter, r *http.Request) {
	h.subscriptionAction(w, r, func(_ context.Context, runtime models.AgentRuntime) error {
		return h.sessions.Cancel(runtime)
	})
}

// subscriptionCode sends the pasted code to the sign-in of the runtime, and answers its state. The code is never logged.
func (h *Handlers) subscriptionCode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PostFormValue("code"))
	h.subscriptionAction(w, r, func(_ context.Context, runtime models.AgentRuntime) error {
		return h.sessions.SubmitCode(runtime, code)
	})
}

// subscriptionAction runs one action of the sign-in and answers the state of the runtime, with the failure of the action
// when it had one.
func (h *Handlers) subscriptionAction(w http.ResponseWriter, r *http.Request, action func(context.Context, models.AgentRuntime) error) {
	runtime, ok := subscriptionRuntime(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	actionErr := action(r.Context(), runtime)
	view := h.subscriptionView(r.Context(), runtime, actionErr)
	web.Render(w, r, http.StatusOK, components.SubscriptionSessionBody(view)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// subscriptionView builds what the fragment shows. The failure of an action, when there is one, is shown as a fixed message
// of its kind: the text of the CLI is never shown.
func (h *Handlers) subscriptionView(ctx context.Context, runtime models.AgentRuntime, actionErr error) components.SubscriptionView {
	view := components.SubscriptionView{Runtime: string(runtime)}
	if actionErr != nil {
		view.Failure = subscriptionFailureText(actionErr)
	}
	session, err := h.sessions.Read(ctx, runtime)
	if err != nil {
		view.StatusError = subscriptionFailureText(err)
		return view
	}
	view.State = string(session.State)
	view.URL = session.URL
	view.AcceptsCode = session.AcceptsCode
	view.StatusError = session.Failure
	return view
}

// subscriptionFailureText is the fixed message of a failed action, by its kind.
func subscriptionFailureText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, agenterrors.ErrLoginInProgress):
		return agenterrors.ErrLoginInProgress.Error()
	case errors.Is(err, agenterrors.ErrLoginNotPending):
		return agenterrors.ErrLoginNotPending.Error()
	case errors.Is(err, agenterrors.ErrCodeNotAccepted):
		return agenterrors.ErrCodeNotAccepted.Error()
	case errors.Is(err, agenterrors.ErrCLINotInstalled):
		return agenterrors.ErrCLINotInstalled.Error()
	case errors.Is(err, agenterrors.ErrNotSubscription):
		return agenterrors.ErrNotSubscription.Error()
	default:
		return agenterrors.ErrSessionUnreadable.Error()
	}
}
