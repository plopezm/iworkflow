package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// A codex provider is a subscription kind like claude-code: it stores no secret and no base URL, and sends no header.
func TestCodexProviderStoresNoSecretNoURLAndNoHeader(t *testing.T) {
	provider, err := models.NewProvider("p1", "Codex", models.KindCodex, "", "", "")
	require.NoError(t, err)

	assert.Equal(t, models.KindCodex, provider.Kind())
	assert.Equal(t, models.CredentialNone, provider.Credential())
	assert.Empty(t, provider.BaseURL())
	assert.False(t, provider.HasSecret())
	name, value := provider.AuthHeader()
	assert.Empty(t, name)
	assert.Empty(t, value)
	assert.True(t, models.IsSubscription(models.KindCodex))
	assert.False(t, provider.SupportsEmbeddings())
}

// A codex provider refuses a secret and a credential kind of its own: the Codex CLI keeps its login.
func TestCodexProviderRefusesASecretOrACredential(t *testing.T) {
	cases := map[string]struct {
		credential models.CredentialKind
		secret     string
	}{
		"secret":     {secret: "sk-test"},
		"credential": {credential: models.CredentialToken},
	}
	for name, tc := range cases {
		_, err := models.NewProvider("p1", "Codex", models.KindCodex, tc.credential, "", tc.secret)
		require.ErrorIs(t, err, berrors.ErrInvalidProvider, name)
	}
}

// A base URL given for a codex provider is dropped, as for claude-code: there is no endpoint to reach.
func TestCodexProviderDropsAGivenBaseURL(t *testing.T) {
	provider, err := models.NewProvider("p1", "Codex", models.KindCodex, "", "https://api.example.test/v1", "")
	require.NoError(t, err)
	assert.Empty(t, provider.BaseURL())
}
