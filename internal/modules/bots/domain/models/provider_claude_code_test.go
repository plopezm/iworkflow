package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// TestClaudeCodeProviderInvariants: a claude-code provider stores nothing: no secret, no credential kind, no base URL.
func TestClaudeCodeProviderInvariants(t *testing.T) {
	tests := []struct {
		name       string
		credential models.CredentialKind
		baseURL    string
		secret     string
		wantErr    bool
		wantCred   models.CredentialKind
		wantURL    string
	}{
		{"bare provider", "", "", "", false, models.CredentialNone, ""},
		{"explicit none", models.CredentialNone, "", "", false, models.CredentialNone, ""},
		{"a leftover base URL is dropped", "", "http://localhost:1/v1", "", false, models.CredentialNone, ""},
		{"a secret is refused", "", "", "sk-leak", true, "", ""},
		{"an api key credential is refused", models.CredentialAPIKey, "", "", true, "", ""},
		{"a token credential is refused", models.CredentialToken, "", "", true, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := models.NewProvider("cc", "Claude", models.KindClaudeCode, tc.credential, tc.baseURL, tc.secret)
			if tc.wantErr {
				assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantCred, provider.Credential())
			assert.Equal(t, tc.wantURL, provider.BaseURL())
			assert.False(t, provider.HasSecret())
			assert.False(t, provider.SupportsEmbeddings(), "the CLI serves chat only")
			name, value := provider.AuthHeader()
			assert.Empty(t, name)
			assert.Empty(t, value)
			assert.False(t, provider.Retired())
		})
	}
}

// TestRetiredAnthropicTokenIsRefusedButStoredProvidersStayReadable: a new Anthropic token is refused; a stored one loads
// through RestoreProvider, reports Retired and sends no header.
func TestRetiredAnthropicTokenIsRefusedButStoredProvidersStayReadable(t *testing.T) {
	_, err := models.NewProvider("a", "Claude", models.KindAnthropic, models.CredentialToken, "", "sub-secret-123")
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider, "a new Anthropic subscription token is refused")

	stored, err := models.RestoreProvider("a", "Claude", models.KindAnthropic, models.CredentialToken, "", "sub-secret-123")
	require.NoError(t, err, "a stored row must still load, or the whole provider list breaks")
	assert.True(t, stored.Retired())
	assert.Equal(t, models.CredentialToken, stored.Credential())
	assert.NotContains(t, stored.String(), "sub-secret-123")
	name, value := stored.AuthHeader()
	assert.Empty(t, name, "a retired token is never sent")
	assert.Empty(t, value)
}

// TestOpenAICompatibleTokenStaysValid: the token credential still belongs to OpenAI-compatible providers.
func TestOpenAICompatibleTokenStaysValid(t *testing.T) {
	provider, err := models.NewProvider("o", "Gateway", models.KindOpenAI, models.CredentialToken, "https://gw.example/v1", "t")
	require.NoError(t, err)
	name, value := provider.AuthHeader()
	assert.Equal(t, "Authorization", name)
	assert.Equal(t, "Bearer t", value)
	assert.False(t, provider.Retired())
}

// TestProviderKindsKeepTheirBehaviour: openai and anthropic keep the validation and headers they had.
func TestProviderKindsKeepTheirBehaviour(t *testing.T) {
	tests := []struct {
		name       string
		kind       models.ProviderKind
		credential models.CredentialKind
		baseURL    string
		secret     string
		wantErr    bool
		wantName   string
		wantValue  string
		wantURL    string
		embeddings bool
	}{
		{"openai api key", models.KindOpenAI, models.CredentialAPIKey, "https://api.openai.com/v1/", "k", false, "Authorization", "Bearer k", "https://api.openai.com/v1", true},
		{"openai without secret", models.KindOpenAI, "", "http://localhost:11434/v1", "", false, "", "", "http://localhost:11434/v1", true},
		{"openai needs a URL", models.KindOpenAI, "", "", "k", true, "", "", "", true},
		{"openai refuses none", models.KindOpenAI, models.CredentialNone, "https://h", "", true, "", "", "", true},
		{"anthropic api key", models.KindAnthropic, models.CredentialAPIKey, "", "k", false, "x-api-key", "k", models.DefaultAnthropicURL, false},
		{"anthropic refuses none", models.KindAnthropic, models.CredentialNone, "", "k", true, "", "", "", false},
		{"unknown kind", models.ProviderKind("gemini"), models.CredentialAPIKey, "https://h", "k", true, "", "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := models.NewProvider("p", "n", tc.kind, tc.credential, tc.baseURL, tc.secret)
			if tc.wantErr {
				assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
				return
			}
			require.NoError(t, err)
			name, value := provider.AuthHeader()
			assert.Equal(t, tc.wantName, name)
			assert.Equal(t, tc.wantValue, value)
			assert.Equal(t, tc.wantURL, provider.BaseURL())
			assert.Equal(t, tc.embeddings, provider.SupportsEmbeddings())
		})
	}
}
