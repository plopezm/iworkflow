package cloud_accounts_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/di"
)

// settingsOAuth answers a sign-in with a fixed URL and keeps the completion, so a test ends the flow itself.
type settingsOAuth struct {
	mu          sync.Mutex
	authURL     string
	authErr     error
	completions []outbound.CompleteFunc
}

func (o *settingsOAuth) Authorize(_ context.Context, _ models.Account, _ string, complete outbound.CompleteFunc) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.authErr != nil {
		return "", o.authErr
	}
	o.completions = append(o.completions, complete)
	return o.authURL, nil
}

func (o *settingsOAuth) Refresh(context.Context, models.Account, string, string) (models.TokenSet, error) {
	return models.TokenSet{}, cerrors.ErrUnauthorized
}

// finish ends the first pending flow with the outcome, as the browser callback would.
func (o *settingsOAuth) finish(tokens models.TokenSet, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.completions[0](tokens, err)
}

// fixedBots is the bot catalog of the tests.
type fixedBots struct{ bots []outbound.BotRef }

func (f fixedBots) ListBots(context.Context) ([]outbound.BotRef, error) { return f.bots, nil }

// settingsFixture is the Settings module over a migrated database, an in-memory vault and a stub OAuth client.
type settingsFixture struct {
	handle *sql.DB
	vault  *facadeVault
	oauth  *settingsOAuth
	server *httptest.Server
	module *di.Module
}

func newSettingsFixture(t *testing.T) *settingsFixture {
	t.Helper()
	handle := dbtest.New(t)
	seedBots(t, handle, "bot-1", "bot-2")
	vault := &facadeVault{items: map[string]string{}}
	oauth := &settingsOAuth{authURL: "https://accounts.example.com/o/oauth2/auth?state=abc"}
	module, err := di.NewModule(di.Deps{
		DB:    handle,
		Vault: vault,
		OAuth: oauth,
		Bots:  fixedBots{bots: []outbound.BotRef{{ID: "bot-1", Name: "Ops"}, {ID: "bot-2", Name: "Support"}}},
		NewID: sequenceID(),
	})
	require.NoError(t, err)
	router := chi.NewRouter()
	module.Routes(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &settingsFixture{handle: handle, vault: vault, oauth: oauth, server: server, module: module}
}

// sequenceID hands out account ids a, b, c, ... so a test knows the id of the account it adds.
func sequenceID() func() (string, error) {
	var mu sync.Mutex
	next := 0
	return func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		id := string(rune('a'+next)) + "-account"
		next++
		return id, nil
	}
}

// post sends a form and returns the status and the body.
func (f *settingsFixture) post(t *testing.T, path string, form url.Values) (int, string) {
	t.Helper()
	resp, err := http.PostForm(f.server.URL+path, form)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// get returns the status and the body of a GET.
func (f *settingsFixture) get(t *testing.T, path string) (int, string) {
	t.Helper()
	resp, err := http.Get(f.server.URL + path)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// renderedSection renders the Settings section as the screen does on its first load.
func renderedSection(t *testing.T, f *settingsFixture) string {
	t.Helper()
	var b strings.Builder
	component := f.module.SettingsContent()(context.Background())
	require.NoError(t, component.Render(context.Background(), &b))
	return b.String()
}

var swapPattern = regexp.MustCompile(`hx-swap="([^"]*)"`)

// requireMorphOnly asserts every swap of a fragment is a morph: a flat outerHTML or innerHTML would reload the state the user
// has open (AGENTS.md §3.5).
func requireMorphOnly(t *testing.T, html string) {
	t.Helper()
	for _, match := range swapPattern.FindAllStringSubmatch(html, -1) {
		assert.True(t, strings.HasPrefix(match[1], "morph:"), "swap %q must be a morph", match[1])
	}
}

func TestTheSectionShowsTheRedirectURIsAndNeverASecretField(t *testing.T) {
	f := newSettingsFixture(t)

	html := renderedSection(t, f)
	assert.Contains(t, html, "http://127.0.0.1")
	assert.Contains(t, html, "http://localhost")
	assert.Contains(t, html, `name="kind"`)
	assert.Contains(t, html, `hx-post="/cloud-accounts/accounts"`)
	assert.NotContains(t, html, `value="SUPER`)
	requireMorphOnly(t, html)
}

func TestAddingAnAccountStoresItsSecretOnlyInTheVault(t *testing.T) {
	f := newSettingsFixture(t)

	status, body := f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"gmail_work"}, "kind": {"google"}, "auth": {"oauth"},
		"client_id": {"client-1"}, "client_secret": {"SUPER-SECRET-VALUE"},
	})
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "gmail_work")
	assert.NotContains(t, body, "SUPER-SECRET-VALUE", "a secret is never rendered back")
	requireMorphOnly(t, body)

	stored, err := persistence.NewAccountRepository(f.handle).List(context.Background())
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, "gmail_work", stored[0].Alias())
	secret, err := f.vault.Get(context.Background(), stored[0].ID(), outbound.SecretClientSecret)
	require.NoError(t, err)
	assert.Equal(t, "SUPER-SECRET-VALUE", secret)
}

func TestAReservedAliasIsRefusedWithTheReasonAndNothingIsStored(t *testing.T) {
	f := newSettingsFixture(t)

	status, body := f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"github"}, "kind": {"google"}, "auth": {"oauth"}, "client_id": {"client-1"},
	})
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "built-in integration")
	stored, err := persistence.NewAccountRepository(f.handle).List(context.Background())
	require.NoError(t, err)
	assert.Empty(t, stored)
}

func TestTheFieldsOfAKindShowOnlyTheFieldsItNeeds(t *testing.T) {
	f := newSettingsFixture(t)

	_, exchange := f.get(t, "/cloud-accounts/fields?kind=exchange&auth=password&alias=mail_ops")
	assert.Contains(t, exchange, `name="user_name"`)
	assert.Contains(t, exchange, `name="password"`)
	assert.Contains(t, exchange, `value="mail_ops"`, "what the user typed is kept")
	assert.NotContains(t, exchange, `name="client_secret"`)
	requireMorphOnly(t, exchange)

	_, adfs := f.get(t, "/cloud-accounts/fields?kind=exchange&auth=adfs&redirect_port=8765")
	assert.Contains(t, adfs, `name="redirect_port"`)
	assert.NotContains(t, adfs, `name="client_secret"`, "AD FS takes no client secret (S4)")
	assert.Contains(t, adfs, "http://localhost:8765/callback", "the ADFS redirect is the port the user entered")

	_, google := f.get(t, "/cloud-accounts/fields?kind=google&auth=password")
	assert.Contains(t, google, `name="client_secret"`)
	assert.NotContains(t, google, `name="password"`, "an invalid sign-in for the kind falls back to the default")
}

func TestConnectOpensTheSignInAndPollsUntilItEnds(t *testing.T) {
	f := newSettingsFixture(t)
	f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"gmail_work"}, "kind": {"google"}, "auth": {"oauth"}, "client_id": {"client-1"},
	})

	status, body := f.post(t, "/cloud-accounts/accounts/a-account/connect", url.Values{})
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `data-cloud-open-url="https://accounts.example.com/o/oauth2/auth?state=abc"`)
	assert.Contains(t, body, `href="https://accounts.example.com/o/oauth2/auth?state=abc"`, "a visible link is the fallback")
	assert.Contains(t, body, `hx-trigger="every 2s"`)
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	requireMorphOnly(t, body)

	f.oauth.finish(models.TokenSet{AccessToken: "a", RefreshToken: "r"}, nil)
	_, polled := f.get(t, "/cloud-accounts/accounts/a-account")
	assert.NotContains(t, polled, `every 2s`, "the card stops refreshing once the sign-in ended")
	assert.NotContains(t, polled, `data-cloud-open-url`)
	assert.Contains(t, polled, "Connected")
}

func TestAFailedSignInShowsItsSafeMessageAndStopsPolling(t *testing.T) {
	f := newSettingsFixture(t)
	f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"gmail_work"}, "kind": {"google"}, "auth": {"oauth"}, "client_id": {"client-1"},
	})
	f.post(t, "/cloud-accounts/accounts/a-account/connect", url.Values{})

	f.oauth.finish(models.TokenSet{}, cerrors.ErrOAuthTimeout)
	_, polled := f.get(t, "/cloud-accounts/accounts/a-account")
	assert.NotContains(t, polled, `every 2s`)
	assert.Contains(t, polled, "the sign-in timed out, connect the account again")
}

func TestWithoutASecretStoreConnectFailsWithAClearMessage(t *testing.T) {
	f := newSettingsFixture(t)
	f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"gmail_work"}, "kind": {"google"}, "auth": {"oauth"}, "client_id": {"client-1"},
	})
	f.vault.getErr = cerrors.ErrSecretStoreUnavailable

	_, body := f.post(t, "/cloud-accounts/accounts/a-account/connect", url.Values{})
	assert.Contains(t, body, "secret store")
	assert.NotContains(t, body, `data-cloud-open-url`, "no sign-in starts without a secret store")
}

func TestAPasswordAccountTakesItsPasswordAndNeverEchoesIt(t *testing.T) {
	f := newSettingsFixture(t)

	status, body := f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"exchange_ops"}, "kind": {"exchange"}, "auth": {"password"},
		"ews_url": {"https://mail.example.com/EWS/Exchange.asmx"}, "user_name": {"CORP\\bot"},
		"password": {"PASSWORD-VALUE-123"},
	})
	assert.Equal(t, http.StatusOK, status)
	assert.NotContains(t, body, "PASSWORD-VALUE-123")
	stored, err := persistence.NewAccountRepository(f.handle).List(context.Background())
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.True(t, stored[0].Connected())
	password, err := f.vault.Get(context.Background(), stored[0].ID(), outbound.SecretPassword)
	require.NoError(t, err)
	assert.Equal(t, "PASSWORD-VALUE-123", password)
}

func TestAssigningBotsReplacesTheListOfTheAccount(t *testing.T) {
	f := newSettingsFixture(t)
	f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"gmail_work"}, "kind": {"google"}, "auth": {"oauth"}, "client_id": {"client-1"},
	})

	status, body := f.post(t, "/cloud-accounts/accounts/a-account/bots", url.Values{"bot": {"bot-2"}})
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "Bots saved.")
	assert.Regexp(t, `value="bot-2"[^>]*checked`, body)
	requireMorphOnly(t, body)

	stored, err := persistence.NewAccountRepository(f.handle).Get(context.Background(), "a-account")
	require.NoError(t, err)
	assert.Equal(t, []string{"bot-2"}, stored.BotIDs())
}

func TestDisconnectAsksForConfirmationThenRemovesTheAccountAndItsSecrets(t *testing.T) {
	f := newSettingsFixture(t)
	f.post(t, "/cloud-accounts/accounts", url.Values{
		"alias": {"gmail_work"}, "kind": {"google"}, "auth": {"oauth"}, "client_id": {"client-1"}, "client_secret": {"s"},
	})

	_, asked := f.get(t, "/cloud-accounts/accounts/a-account?confirm=disconnect")
	assert.Contains(t, asked, "Disconnect this account?")
	assert.Contains(t, asked, `hx-post="/cloud-accounts/accounts/a-account/disconnect"`)
	requireMorphOnly(t, asked)

	status, body := f.post(t, "/cloud-accounts/accounts/a-account/disconnect", url.Values{})
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "Account disconnected.")
	stored, err := persistence.NewAccountRepository(f.handle).List(context.Background())
	require.NoError(t, err)
	assert.Empty(t, stored)
	assert.Empty(t, f.vault.items, "the secrets leave with the account")
}
