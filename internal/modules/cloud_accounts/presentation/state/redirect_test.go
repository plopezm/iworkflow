package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/presentation/state"
)

func TestOnlyAnOAuthCardOffersTheClientSecretForm(t *testing.T) {
	google, err := models.NewAccount("a1", "g", models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "id"})
	require.NoError(t, err)
	password, err := models.NewAccount("a2", "ex", models.KindExchange, models.AuthPassword, models.Settings{EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "u"})
	require.NoError(t, err)
	assert.True(t, state.CardOf(google, nil).CanClientSecret)
	assert.False(t, state.CardOf(password, nil).CanClientSecret)
}

// The shown redirect URIs must be the ones the OAuth client sends: the loopback host and the /callback path, with the port the
// listener picks (Google and Microsoft) or the port the user enters (AD FS).
func TestRedirectURIsShownAreTheURIsTheOAuthClientSends(t *testing.T) {
	assert.Equal(t, "http://127.0.0.1/callback", state.RedirectURIOf("google", "oauth", ""), "Google sends http://127.0.0.1:<port>/callback")
	assert.Equal(t, "http://localhost/callback", state.RedirectURIOf("microsoft", "oauth", ""), "Microsoft sends http://localhost:<port>/callback")
	assert.Equal(t, "http://localhost:8443/callback", state.RedirectURIOf("exchange", "adfs", "8443"), "AD FS sends http://localhost:<port>/callback")
	assert.Equal(t, "http://localhost:<port>/callback", state.RedirectURIOf("exchange", "adfs", ""), "AD FS placeholder until a port is entered")
	assert.Empty(t, state.RedirectURIOf("exchange", "password", ""), "a password account has no redirect")
}

func TestFieldsShowTheRedirectURIOfTheKind(t *testing.T) {
	assert.Equal(t, "http://localhost/callback", state.FieldsFor("microsoft", "oauth", state.Entered{}).RedirectURI)
	assert.Equal(t, "http://127.0.0.1/callback", state.FieldsFor("google", "oauth", state.Entered{}).RedirectURI)
}
