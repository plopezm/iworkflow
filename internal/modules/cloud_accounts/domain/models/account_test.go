package models_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

func googleSettings() models.Settings {
	return models.Settings{ClientID: "client-123.apps.googleusercontent.com"}
}

func adfsSettings() models.Settings {
	return models.Settings{
		ClientID:     "adfs-client",
		AuthorityURL: "https://adfs.example.com/adfs",
		ResourceURI:  "https://outlook.example.com/",
		RedirectPort: 8765,
		EWSURL:       "https://mail.example.com/EWS/Exchange.asmx",
	}
}

func TestNewAccountAcceptsEveryKindAndAuthPair(t *testing.T) {
	cases := []struct {
		name     string
		kind     models.Kind
		auth     models.Auth
		settings models.Settings
	}{
		{"google oauth", models.KindGoogle, models.AuthOAuth, googleSettings()},
		{"microsoft oauth", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "ms-client"}},
		{"exchange adfs", models.KindExchange, models.AuthADFS, adfsSettings()},
		{"exchange password", models.KindExchange, models.AuthPassword, models.Settings{
			EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "CORP\\bot",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			account, err := models.NewAccount("acc-1", "work_mail", tc.kind, tc.auth, tc.settings)
			require.NoError(t, err)
			assert.Equal(t, "acc-1", account.ID())
			assert.Equal(t, "work_mail", account.Alias())
			assert.Equal(t, tc.kind, account.Kind())
			assert.Equal(t, tc.auth, account.Auth())
			assert.False(t, account.Connected())
			assert.Empty(t, account.LastError())
			assert.Empty(t, account.BotIDs(), "a new account is visible to no bot")
		})
	}
}

func TestNewAccountRejectsAliasesOutsideThePattern(t *testing.T) {
	bad := []string{"", "Work", "1mail", "mail-box", "mail box", "a" + strings.Repeat("b", 48)}
	for _, alias := range bad {
		_, err := models.NewAccount("acc", alias, models.KindGoogle, models.AuthOAuth, googleSettings())
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "alias %q", alias)
	}
	_, err := models.NewAccount("acc", "a"+strings.Repeat("b", 47), models.KindGoogle, models.AuthOAuth, googleSettings())
	assert.NoError(t, err, "48 characters is the limit")
}

func TestNewAccountRejectsAuthThatDoesNotMatchTheKind(t *testing.T) {
	cases := []struct {
		kind models.Kind
		auth models.Auth
	}{
		{models.KindGoogle, models.AuthADFS},
		{models.KindGoogle, models.AuthPassword},
		{models.KindMicrosoft, models.AuthPassword},
		{models.KindMicrosoft, models.AuthADFS},
		{models.KindExchange, models.AuthOAuth},
		{models.Kind("yahoo"), models.AuthOAuth},
	}
	for _, tc := range cases {
		_, err := models.NewAccount("acc", "mail", tc.kind, tc.auth, adfsSettings())
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "%s/%s", tc.kind, tc.auth)
	}
}

func TestMicrosoftTenantDefaultsToCommonAndCannotAlterTheURL(t *testing.T) {
	account, err := models.NewAccount("acc", "ms", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "c"})
	require.NoError(t, err)
	assert.Equal(t, models.DefaultTenant, account.Settings().Tenant)
	assert.Equal(t, "common", account.Settings().Tenant)

	for _, tenant := range []string{"contoso.onmicrosoft.com", "8d1c2f6e-1111-4a2b-9c3d-0123456789ab", "organizations"} {
		_, err := models.NewAccount("acc", "ms", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "c", Tenant: tenant})
		assert.NoError(t, err, tenant)
	}
	for _, tenant := range []string{"x/../y", "a?b", "a#b", "evil.com@login", "a:b", "a b", "a/b", strings.Repeat("a", 65)} {
		_, err := models.NewAccount("acc", "ms", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "c", Tenant: tenant})
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "tenant %q", tenant)
	}
}

func TestEveryURLOfAnADFSOrExchangeAccountMustBeHTTPS(t *testing.T) {
	for _, authority := range []string{"http://adfs.example.com/adfs", "ftp://adfs.example.com", "adfs.example.com", "https://user:pw@adfs.example.com", "https://adfs.example.com/x#frag"} {
		settings := adfsSettings()
		settings.AuthorityURL = authority
		_, err := models.NewAccount("acc", "mail", models.KindExchange, models.AuthADFS, settings)
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "authority %q", authority)
	}
	for _, ews := range []string{"http://mail.example.com/EWS/Exchange.asmx", "mail.example.com", ""} {
		settings := models.Settings{EWSURL: ews, UserName: "bot"}
		_, err := models.NewAccount("acc", "mail", models.KindExchange, models.AuthPassword, settings)
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "ews %q", ews)
	}
}

func TestADFSAccountNeedsItsOwnFieldsAndAValidRedirectPort(t *testing.T) {
	for _, port := range []int{0, -1, 65536} {
		settings := adfsSettings()
		settings.RedirectPort = port
		_, err := models.NewAccount("acc", "mail", models.KindExchange, models.AuthADFS, settings)
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "port %d", port)
	}
	for _, drop := range []func(*models.Settings){
		func(s *models.Settings) { s.ClientID = "" },
		func(s *models.Settings) { s.ResourceURI = "" },
		func(s *models.Settings) { s.AuthorityURL = "" },
	} {
		settings := adfsSettings()
		drop(&settings)
		_, err := models.NewAccount("acc", "mail", models.KindExchange, models.AuthADFS, settings)
		assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
	}
}

func TestPasswordAccountKeepsOnlyItsUserAndEWSURL(t *testing.T) {
	account, err := models.NewAccount("acc", "mail", models.KindExchange, models.AuthPassword, models.Settings{
		ClientID: "ignored", AuthorityURL: "https://ignored", RedirectPort: 99,
		EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "CORP\\bot",
	})
	require.NoError(t, err)
	assert.Equal(t, models.Settings{EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "CORP\\bot"}, account.Settings())
}

func TestPlainUserNamesAndClientIDsRejectControlCharacters(t *testing.T) {
	_, err := models.NewAccount("acc", "mail", models.KindExchange, models.AuthPassword, models.Settings{
		EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "bot\r\nX-Injected: 1",
	})
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)

	_, err = models.NewAccount("acc", "mail", models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "a b"})
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
	_, err = models.NewAccount("acc", "mail", models.KindGoogle, models.AuthOAuth, models.Settings{})
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "google needs a client id")
}

func TestNewAccountNeedsAnID(t *testing.T) {
	_, err := models.NewAccount("  ", "mail", models.KindGoogle, models.AuthOAuth, googleSettings())
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
}

func TestWithConnectionReturnsACopyWithTheNewState(t *testing.T) {
	account, err := models.NewAccount("acc", "mail", models.KindGoogle, models.AuthOAuth, googleSettings())
	require.NoError(t, err)

	connected := account.WithConnection(true, "")
	assert.True(t, connected.Connected())
	assert.False(t, account.Connected(), "the original is unchanged")

	failed := connected.WithConnection(false, "the sign-in timed out")
	assert.False(t, failed.Connected())
	assert.Equal(t, "the sign-in timed out", failed.LastError())
}

func TestWithBotsDeduplicatesAndRejectsEmptyIDs(t *testing.T) {
	account, err := models.NewAccount("acc", "mail", models.KindGoogle, models.AuthOAuth, googleSettings())
	require.NoError(t, err)

	assigned, err := account.WithBots([]string{"bot-b", " bot-a ", "bot-b"})
	require.NoError(t, err)
	assert.Equal(t, []string{"bot-a", "bot-b"}, assigned.BotIDs())
	assert.Empty(t, account.BotIDs(), "the original is unchanged")

	cleared, err := assigned.WithBots(nil)
	require.NoError(t, err)
	assert.Empty(t, cleared.BotIDs())

	_, err = account.WithBots([]string{"bot-a", " "})
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
}

func TestExpectedHostsAreTheProviderHostsOfTheAccount(t *testing.T) {
	google, err := models.NewAccount("g", "g", models.KindGoogle, models.AuthOAuth, googleSettings())
	require.NoError(t, err)
	hosts, err := models.ExpectedHosts(google)
	require.NoError(t, err)
	assert.Equal(t, []string{"gmail.googleapis.com", "www.googleapis.com"}, hosts)

	ms, err := models.NewAccount("m", "m", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "c"})
	require.NoError(t, err)
	hosts, err = models.ExpectedHosts(ms)
	require.NoError(t, err)
	assert.Equal(t, []string{"graph.microsoft.com"}, hosts)

	ex, err := models.NewAccount("e", "e", models.KindExchange, models.AuthADFS, adfsSettings())
	require.NoError(t, err)
	hosts, err = models.ExpectedHosts(ex)
	require.NoError(t, err)
	assert.Equal(t, []string{"mail.example.com"}, hosts)
}

func TestTokenSetIsValidOnlyBeforeItsExpiryMinusTheSkew(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	token := models.TokenSet{AccessToken: "a", RefreshToken: "r", ExpiresAt: now.Add(5 * time.Minute)}
	assert.True(t, token.Valid(now, time.Minute))
	assert.False(t, token.Valid(now.Add(4*time.Minute+1*time.Second), time.Minute))
	assert.False(t, models.TokenSet{}.Valid(now, 0), "an unknown expiry is not valid")
}
