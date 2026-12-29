package bots_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/presentation/state"
)

// runningLogins is a sign-in that is still running and waits for a code; the code the fake refuses is the one a double
// submit or a blank code produces.
type runningLogins struct{ fakeSubscriptionLogins }

func (runningLogins) Pending(models.ProviderKind) outbound.LoginSnapshot {
	return outbound.LoginSnapshot{Active: true, URL: "https://claude.ai/oauth/authorize?state=run", AcceptsCode: true}
}

// A refused action of a sign-in that still runs answers the signing-in view with the failure: the link, the code field and
// the cancel stay, the poll keeps running, and the typed code is never rendered back.
func TestRefusedCodeWhileSigningInKeepsTheSigningInView(t *testing.T) {
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	id := claudeCodeProviderID(t, providerFixture{repo: repo})
	logins := runningLogins{}
	r := chi.NewRouter()
	inbound.NewHandlers(inbound.UseCases{
		SubscriptionStatus:      application.NewSubscriptionStatus(repo, logins),
		StartSubscriptionLogin:  application.NewStartSubscriptionLogin(repo, logins),
		CancelSubscriptionLogin: application.NewCancelSubscriptionLogin(repo, logins),
		SubmitSubscriptionCode:  application.NewSubmitSubscriptionCode(repo, logins),
	}).Mount(r)

	req, err := http.NewRequest(http.MethodPost, state.ProviderSessionCodePath(id), strings.NewReader(url.Values{"code": {"  SECRET-9  "}}.Encode()))
	require.NoError(t, err)
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `class="session-signing-in"`, "the poll keeps running while the sign-in runs")
	assert.Contains(t, body, "data-login-code", "the code field stays")
	assert.Contains(t, body, "Open the authorization link", "the link stays")
	assert.Contains(t, body, "Cancel sign-in", "the cancel stays")
	assert.Contains(t, body, "not waiting for a code", "the failure is shown")
	assert.NotContains(t, body, "Sign-in failed or timed out", "a running sign-in is not a failed one")
	assert.NotContains(t, body, "SECRET-9", "the typed code is never rendered back")
}
