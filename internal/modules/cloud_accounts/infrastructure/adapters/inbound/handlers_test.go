package inbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// fakeStore holds one account; the methods a disconnect never reaches stay unimplemented.
type fakeStore struct {
	outbound.AccountStore
	account models.Account
}

func (s fakeStore) Get(context.Context, string) (models.Account, error) { return s.account, nil }
func (s fakeStore) List(context.Context) ([]models.Account, error) {
	return []models.Account{s.account}, nil
}

// lockedVault refuses to delete the secrets, so the disconnect fails before the account is removed.
type lockedVault struct{ outbound.SecretVault }

func (lockedVault) DeleteAccount(context.Context, string) error {
	return errors.New("secret store locked")
}

type noBots struct{}

func (noBots) ListBots(context.Context) ([]outbound.BotRef, error) { return nil, nil }

type idleFlows struct{ Flows }

func (idleFlows) URL(string) (string, bool) { return "", false }

// pendingFlows reports a browser sign-in of every account as pending.
type pendingFlows struct{ Flows }

func (pendingFlows) URL(string) (string, bool) { return "https://login.example.com/auth", true }

// A failed disconnect answers with the whole section, the target of the confirm button, and the reason on that account.
func TestAFailedDisconnectRedrawsTheSectionWithTheReasonOnTheAccount(t *testing.T) {
	account, err := models.NewAccount("a1", "gmail_work", models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "client-1"})
	require.NoError(t, err)
	store, vault := fakeStore{account: account}, lockedVault{}
	h := NewHandlers(Deps{
		List: application.NewListAccounts(store), Get: application.NewGetAccount(store),
		Remove: application.NewDeleteAccount(store, vault, application.NewTokenBook(store, vault, nil, nil)),
		Bots:   noBots{}, Flows: idleFlows{}, Forget: func(string) {},
	})
	r := chi.NewRouter()
	h.Mount(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/cloud-accounts/accounts/a1/disconnect", nil))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `id="cloud-accounts"`)
	assert.Contains(t, rec.Body.String(), `id="cloud-account-a1"`)
	assert.Contains(t, rec.Body.String(), "secret store locked")
}

// The card poll keeps the notice it shows through ?notice=, but only a notice the screen knows is rendered.
func TestTheCardKeepsItsNoticeOnlyWhenItNamesOneOfTheScreen(t *testing.T) {
	account, err := models.NewAccount("a1", "gmail_work", models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "client-1"})
	require.NoError(t, err)
	store := fakeStore{account: account}
	h := NewHandlers(Deps{Get: application.NewGetAccount(store), Bots: noBots{}, Flows: idleFlows{}})
	r := chi.NewRouter()
	h.Mount(r)

	for target, shown := range map[string]bool{
		"/cloud-accounts/accounts/a1?notice=bots_saved": true,
		"/cloud-accounts/accounts/a1?notice=<script>":   false,
		"/cloud-accounts/accounts/a1":                   false,
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		assert.Equal(t, http.StatusOK, rec.Code, target)
		assert.Equal(t, shown, strings.Contains(rec.Body.String(), "Bots saved."), target)
		assert.NotContains(t, rec.Body.String(), "<script>", target)
	}
}

// The "sign-in started" notice is shown on a card whose sign-in is pending, and not on an idle card.
func TestTheSignInStartedNoticeShowsOnlyOnAPendingCard(t *testing.T) {
	account, err := models.NewAccount("a1", "gmail_work", models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "client-1"})
	require.NoError(t, err)
	store := fakeStore{account: account}
	cases := map[string]struct {
		flows Flows
		shown bool
	}{
		"idle":    {flows: idleFlows{}, shown: false},
		"pending": {flows: pendingFlows{}, shown: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := NewHandlers(Deps{Get: application.NewGetAccount(store), Bots: noBots{}, Flows: c.flows})
			r := chi.NewRouter()
			h.Mount(r)

			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/cloud-accounts/accounts/a1?notice=sign_in_started", nil))

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, c.shown, strings.Contains(rec.Body.String(), "Sign-in started."))
		})
	}
}
