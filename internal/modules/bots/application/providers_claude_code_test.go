package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// TestCreateClaudeCodeProviderStoresNoSecret: the kind needs no key and no URL, and a typed key is refused.
func TestCreateClaudeCodeProviderStoresNoSecret(t *testing.T) {
	repo := newFakeRepo()
	create := application.NewCreateProvider(repo, &sequenceIDs{})
	ctx := context.Background()

	provider, err := create.Execute(ctx, application.ProviderInput{Name: "Claude Code", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	assert.Equal(t, models.CredentialNone, provider.Credential())
	assert.False(t, provider.HasSecret())
	assert.Len(t, repo.providers, 1)

	_, err = create.Execute(ctx, application.ProviderInput{Name: "Leaky", Kind: models.KindClaudeCode, Secret: "sk-typed"})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Len(t, repo.providers, 1, "a refused provider is not stored")
}

// TestSwitchingToClaudeCodeDropsTheStoredKey: an update to claude-code clears the stored key and credential, because the
// CLI keeps the login. Without this the switch would fail on the old secret.
func TestSwitchingToClaudeCodeDropsTheStoredKey(t *testing.T) {
	repo := newFakeRepo()
	openai, _ := seededProviders(t, repo)
	update := application.NewUpdateProvider(repo, repo)

	switched, err := update.Execute(context.Background(), openai.ID(), application.ProviderInput{Name: "Claude Code", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	assert.Equal(t, models.KindClaudeCode, switched.Kind())
	assert.False(t, switched.HasSecret())
	assert.Equal(t, models.CredentialNone, switched.Credential())
	assert.Empty(t, switched.BaseURL())
	assert.Equal(t, switched, repo.providers[openai.ID()])
}

// TestRetiredAnthropicProviderNeedsAChoiceOnUpdate: a stored Anthropic token is readable, but an update keeps the token
// and fails with a clear invalid-provider error; the user picks an API key or claude-code.
func TestRetiredAnthropicProviderNeedsAChoiceOnUpdate(t *testing.T) {
	repo := newFakeRepo()
	legacy, err := models.RestoreProvider("legacy", "Claude", models.KindAnthropic, models.CredentialToken, "", "sub-secret")
	require.NoError(t, err)
	repo.providers[legacy.ID()] = legacy
	update := application.NewUpdateProvider(repo, repo)
	ctx := context.Background()

	_, err = update.Execute(ctx, legacy.ID(), application.ProviderInput{Name: "Claude 2", Kind: models.KindAnthropic})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider, "the token is retired, so a plain edit cannot keep it")

	moved, err := update.Execute(ctx, legacy.ID(), application.ProviderInput{Name: "Claude Code", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	assert.Equal(t, models.KindClaudeCode, moved.Kind())
	assert.False(t, moved.HasSecret(), "the retired token is dropped by the switch")
}
