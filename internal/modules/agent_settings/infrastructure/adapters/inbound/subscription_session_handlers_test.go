package inbound_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound"
)

// signInPort is the sign-in of the handler tests: a status and a progress the test sets, and the calls it receives.
type signInPort struct {
	loggedIn  bool
	probeErr  error
	progress  outbound.LoginProgress
	startErr  error
	started   int
	submitted []string
}

func (p *signInPort) Probe(_ context.Context, _ models.AgentRuntime) (bool, error) {
	return p.loggedIn, p.probeErr
}

func (p *signInPort) Start(_ context.Context, _ models.AgentRuntime) error {
	p.started++
	return p.startErr
}

func (p *signInPort) Progress(_ models.AgentRuntime) outbound.LoginProgress { return p.progress }

func (p *signInPort) Cancel(_ models.AgentRuntime) error { return nil }

func (p *signInPort) SubmitCode(_ models.AgentRuntime, code string) error {
	p.submitted = append(p.submitted, code)
	return nil
}

// sessionRouter mounts the agent settings handlers with the sign-in control over port.
func sessionRouter(port outbound.SubscriptionSessionPort) http.Handler {
	handlers := inbound.NewHandlers(nil, nil, nil, nil, nil).
		WithSubscriptionSessions(application.NewSubscriptionSessions(port))
	router := chi.NewRouter()
	handlers.Mount(router)
	return router
}

func serveSession(t *testing.T, router http.Handler, method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// The session fragment of a runtime with a subscription answers its state and the sign-in control of that state.
func TestSessionFragmentShowsTheStateAndItsSignInControl(t *testing.T) {
	router := sessionRouter(&signInPort{})

	rec := serveSession(t, router, http.MethodGet, "/agent-settings/session/codex", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "Not connected")
	assert.Contains(t, body, `hx-post="/agent-settings/session/codex/login"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`, "the body morphs inside the listener")
	assert.NotContains(t, body, "session-signing-in")
}

// A sign-in in progress carries its link, its marker for the poll, and the code field only when the CLI takes a code.
func TestSigningInShowsTheLinkAndTheCodeFieldOnlyWhenTheCLITakesOne(t *testing.T) {
	router := sessionRouter(&signInPort{progress: outbound.LoginProgress{Active: true, URL: "https://auth.example/x", AcceptsCode: true}})

	body := serveSession(t, router, http.MethodGet, "/agent-settings/session/claude", nil).Body.String()

	assert.Contains(t, body, "session-signing-in")
	assert.Contains(t, body, `href="https://auth.example/x"`)
	assert.Contains(t, body, `hx-post="/agent-settings/session/claude/code"`)
	assert.Contains(t, body, `data-login-code`)
	assert.Contains(t, body, `hx-post="/agent-settings/session/claude/cancel"`)

	noCode := sessionRouter(&signInPort{progress: outbound.LoginProgress{Active: true, URL: "https://auth.example/y"}})
	assert.NotContains(t, serveSession(t, noCode, http.MethodGet, "/agent-settings/session/codex", nil).Body.String(), `data-login-code`)
}

// The sign-in starts through the same control for claude and codex, and the answer shows the progress it reached.
func TestLoginStartsTheSignInForClaudeAndCodex(t *testing.T) {
	for _, runtime := range []string{"claude", "codex"} {
		port := &signInPort{}
		router := sessionRouter(port)

		rec := serveSession(t, router, http.MethodPost, "/agent-settings/session/"+runtime+"/login", nil)

		require.Equal(t, http.StatusOK, rec.Code, runtime)
		assert.Equal(t, 1, port.started, runtime)
	}
}

// A start refused because another sign-in of the CLI runs is answered as that failure, in fixed words.
func TestLoginRefusedWhileAnotherRunsIsAnsweredAsAFailure(t *testing.T) {
	port := &signInPort{startErr: agenterrors.ErrLoginInProgress}
	router := sessionRouter(port)

	body := serveSession(t, router, http.MethodPost, "/agent-settings/session/codex/login", nil).Body.String()

	assert.Contains(t, body, agenterrors.ErrLoginInProgress.Error())
}

// A runtime with no subscription has no sign-in control: the route does not exist for it.
func TestSessionRoutesRefuseARuntimeWithoutASubscription(t *testing.T) {
	router := sessionRouter(&signInPort{})

	rec := serveSession(t, router, http.MethodGet, "/agent-settings/session/pi", nil)

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, 404, serveSession(t, router, http.MethodPost, "/agent-settings/session/cursor/login", nil).Code)
}

// The pasted code reaches the sign-in trimmed, and the page answers the state.
func TestPastedCodeReachesTheSignIn(t *testing.T) {
	port := &signInPort{progress: outbound.LoginProgress{Active: true, AcceptsCode: true}}
	router := sessionRouter(port)

	serveSession(t, router, http.MethodPost, "/agent-settings/session/claude/code", url.Values{"code": {"  abc123 \n"}})

	assert.Equal(t, []string{"abc123"}, port.submitted)
}

// A failed probe with an unreadable status shows the fixed text of the error, never the text of the CLI.
func TestUnreadableStatusShowsTheFixedMessage(t *testing.T) {
	router := sessionRouter(&signInPort{probeErr: agenterrors.ErrSessionUnreadable})

	body := serveSession(t, router, http.MethodGet, "/agent-settings/session/codex", nil).Body.String()

	assert.Contains(t, body, agenterrors.ErrSessionUnreadable.Error())
	assert.Contains(t, body, "Failed")
}

// A status that cannot be read is a status, not a failed action: it is shown without the action prefix.
func TestUnreadableStatusIsNotShownAsAFailedAction(t *testing.T) {
	router := sessionRouter(&signInPort{probeErr: agenterrors.ErrSessionUnreadable})

	body := serveSession(t, router, http.MethodGet, "/agent-settings/session/claude", nil).Body.String()

	assert.NotContains(t, body, "The action failed:")
	assert.Contains(t, body, agenterrors.ErrSessionUnreadable.Error())
}
