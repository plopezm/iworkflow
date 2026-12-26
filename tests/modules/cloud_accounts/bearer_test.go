package cloud_accounts_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	zkeyring "github.com/zalando/go-keyring"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/keyring"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/oauth/bearer"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
)

// getError performs a GET that is expected to fail and returns the error, closing any response.
func getError(client *http.Client, target string) error {
	resp, err := client.Get(target)
	if resp != nil {
		_ = resp.Body.Close()
	}
	return err
}

var bearerNow = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// stubOAuth answers refreshes with refresh and counts them.
type stubOAuth struct {
	refresh   func(context.Context, models.Account, string, string) (models.TokenSet, error)
	refreshes atomic.Int32
}

func (s *stubOAuth) Authorize(context.Context, models.Account, string, outbound.CompleteFunc) (string, error) {
	return "", cerrors.ErrWrongAuth
}

func (s *stubOAuth) Refresh(ctx context.Context, account models.Account, secret string, refreshToken string) (models.TokenSet, error) {
	s.refreshes.Add(1)
	return s.refresh(ctx, account, secret, refreshToken)
}

// bearerFixture is an AD FS account served by server, with the real store, keyring vault and token book.
type bearerFixture struct {
	store      *persistence.AccountRepository
	vault      *keyring.Vault
	tokens     *application.TokenBook
	oauth      *stubOAuth
	authorizer *bearer.Authorizer
	account    models.Account
}

func newBearerFixture(t *testing.T, server *httptest.Server, refresh func(context.Context, models.Account, string, string) (models.TokenSet, error)) bearerFixture {
	t.Helper()
	zkeyring.MockInit()
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	vault := keyring.NewVault()
	oauth := &stubOAuth{refresh: refresh}
	tokens := application.NewTokenBook(store, vault, oauth, func() time.Time { return bearerNow })
	ids := func() (string, error) { return "acc-bearer", nil }
	account, err := application.NewCreateAccount(store, vault, ids).Execute(context.Background(), application.CreateAccountInput{
		Alias: "corp", Kind: models.KindExchange, Auth: models.AuthADFS,
		Settings: models.Settings{
			ClientID: "adfs-client", AuthorityURL: server.URL, ResourceURI: "https://mail.example.com/",
			RedirectPort: 8765, EWSURL: server.URL + "/EWS/Exchange.asmx",
		},
	})
	require.NoError(t, err)
	require.NoError(t, tokens.Save(context.Background(), account.ID(), models.TokenSet{
		AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresAt: bearerNow.Add(time.Hour),
	}))
	authorize := application.NewAuthorizeAccount(store, tokens)
	return bearerFixture{
		store: store, vault: vault, tokens: tokens, oauth: oauth, account: account,
		authorizer: bearer.NewAuthorizer(authorize, server.Client().Transport),
	}
}

func TestBearerClientInjectsTheTokenOverHTTPSToTheAccountHost(t *testing.T) {
	var seen atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("Authorization"))
	}))
	defer server.Close()
	fixture := newBearerFixture(t, server, nil)

	client, err := fixture.authorizer.Client(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	resp, err := client.Get(server.URL + "/EWS/Exchange.asmx")

	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, "Bearer access-1", seen.Load())
	assert.Greater(t, client.Timeout, time.Duration(0), "every request has a timeout")
}

func TestBearerClientRefusesPlainHTTP(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer server.Close()
	fixture := newBearerFixture(t, server, nil)

	client, err := fixture.authorizer.Client(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	err = getError(client, "http://"+strings.TrimPrefix(server.URL, "https://")+"/anything")

	require.Error(t, err)
	assert.Equal(t, int32(0), hits.Load(), "no request with a token leaves over http")
}

func TestBearerClientNeverSendsTheTokenToAnotherHost(t *testing.T) {
	var hits atomic.Int32
	trusted := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer trusted.Close()
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer elsewhere.Close()
	fixture := newBearerFixture(t, trusted, nil)

	client, err := fixture.authorizer.Client(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	err = getError(client, elsewhere.URL+"/collect")

	require.Error(t, err)
	assert.Equal(t, int32(0), hits.Load())
}

func TestBearerClientDoesNotFollowRedirects(t *testing.T) {
	var second atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.test/steal", http.StatusFound)
	})
	mux.HandleFunc("/next", func(http.ResponseWriter, *http.Request) { second.Add(1) })
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	fixture := newBearerFixture(t, server, nil)

	client, err := fixture.authorizer.Client(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	err = getError(client, server.URL+"/start")

	assert.ErrorIs(t, err, cerrors.ErrRedirectRefused)
	assert.Equal(t, int32(0), second.Load())
}

func TestBearerClientRefreshesAnExpiredTokenBeforeTheRequest(t *testing.T) {
	var seen atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("Authorization"))
	}))
	defer server.Close()
	fixture := newBearerFixture(t, server, func(context.Context, models.Account, string, string) (models.TokenSet, error) {
		return models.TokenSet{AccessToken: "access-2", RefreshToken: "refresh-2", ExpiresAt: bearerNow.Add(time.Hour)}, nil
	})
	require.NoError(t, fixture.tokens.Save(context.Background(), fixture.account.ID(), models.TokenSet{
		AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresAt: bearerNow.Add(-time.Minute),
	}))

	client, err := fixture.authorizer.Client(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	resp, err := client.Get(server.URL + "/EWS/Exchange.asmx")

	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, "Bearer access-2", seen.Load())
	assert.Equal(t, int32(1), fixture.oauth.refreshes.Load())
}

func TestBearerClientReturnsUnauthorizedAndDisconnectsWhenTheRefreshIsRefused(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("no request may be sent without a valid token")
	}))
	defer server.Close()
	fixture := newBearerFixture(t, server, func(context.Context, models.Account, string, string) (models.TokenSet, error) {
		return models.TokenSet{}, cerrors.ErrUnauthorized
	})
	require.NoError(t, fixture.store.SetConnection(context.Background(), fixture.account.ID(), true, ""))
	require.NoError(t, fixture.tokens.Save(context.Background(), fixture.account.ID(), models.TokenSet{
		AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresAt: bearerNow.Add(-time.Minute),
	}))

	client, err := fixture.authorizer.Client(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	err = getError(client, server.URL+"/EWS/Exchange.asmx")

	assert.ErrorIs(t, err, cerrors.ErrUnauthorized)
	stored, err := fixture.store.Get(context.Background(), fixture.account.ID())
	require.NoError(t, err)
	assert.False(t, stored.Connected(), "the account asks the user to connect again")
	assert.NotEmpty(t, stored.LastError())
}

func TestBearerAuthorizerRefusesPasswordAccounts(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	fixture := newBearerFixture(t, server, nil)
	password, err := application.NewCreateAccount(fixture.store, fixture.vault, func() (string, error) { return "acc-pw", nil }).
		Execute(context.Background(), application.CreateAccountInput{
			Alias: "pw", Kind: models.KindExchange, Auth: models.AuthPassword,
			Settings: models.Settings{EWSURL: server.URL + "/EWS/Exchange.asmx", UserName: "bot"},
		})
	require.NoError(t, err)

	_, err = fixture.authorizer.Client(context.Background(), password.ID())

	assert.ErrorIs(t, err, cerrors.ErrWrongAuth)
}
