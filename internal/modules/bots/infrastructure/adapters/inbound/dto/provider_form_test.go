package dto

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// The editor always sends a credential, but a Claude Code provider has none: the claude CLI keeps its own login. The form
// must not send one for that kind, or the provider cannot be saved from the screen at all.
func TestProviderFormSendsNoCredentialForClaudeCode(t *testing.T) {
	form := ProviderForm{Name: "Claude Code", Kind: "claude-code", Credential: "api_key"}

	input := form.Input()

	assert.Equal(t, models.CredentialKind(""), input.Credential)
	provider, err := models.NewProvider("provider-a", input.Name, input.Kind, input.Credential, input.BaseURL, input.Secret)
	require.NoError(t, err)
	assert.Equal(t, models.CredentialNone, provider.Credential())
}

// A token chosen for a subscription kind is passed on, so the domain refuses it: a stored token is never dropped silently.
// The key typed in the hidden field is dropped, as it was never stored.
func TestProviderFormPassesATokenOfAClaudeCodeToTheDomain(t *testing.T) {
	form := ProviderForm{Name: "Claude Code", Kind: "claude-code", Credential: "token", Secret: "tok", BaseURL: "https://ignored.example/v1"}

	input := form.Input()

	assert.Equal(t, models.CredentialKind("token"), input.Credential)
	assert.Empty(t, input.Secret)
	assert.Empty(t, input.BaseURL)
	_, err := models.NewProvider("provider-a", input.Name, input.Kind, input.Credential, input.BaseURL, input.Secret)
	require.ErrorContains(t, err, "credential kind")
}

// The other kinds keep the credential the user chose.
func TestProviderFormKeepsTheCredentialOfOtherKinds(t *testing.T) {
	form := ProviderForm{Name: "Local", Kind: "openai", Credential: "token"}

	assert.Equal(t, models.CredentialKind("token"), form.Input().Credential)
}

// A codex provider has no credential, as a claude-code one: the default key the editor sends is dropped.
func TestCodexFormDropsTheDefaultCredential(t *testing.T) {
	input := ProviderForm{Kind: "codex", Credential: "api_key"}.Input()

	assert.Equal(t, models.KindCodex, input.Kind)
	assert.Equal(t, models.CredentialKind(""), input.Credential)
}
