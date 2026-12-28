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

// TestCreateClaudeCodeProviderStoresNoSecret: the kind needs no key and no URL. Values left in the fields the editor hides for a
// subscription kind (a key, a base URL typed before the kind was switched) are ignored: the save is not refused for controls the
// user cannot see, and nothing of them is stored.
func TestCreateClaudeCodeProviderStoresNoSecret(t *testing.T) {
	repo := newFakeRepo()
	create := application.NewCreateProvider(repo, &sequenceIDs{})
	ctx := context.Background()

	provider, err := create.Execute(ctx, application.ProviderInput{Name: "Claude Code", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	assert.Equal(t, models.CredentialNone, provider.Credential())
	assert.False(t, provider.HasSecret())
	assert.Len(t, repo.providers, 1)

	hidden, err := create.Execute(ctx, application.ProviderInput{Name: "Hidden", Kind: models.KindClaudeCode, Secret: "sk-typed", BaseURL: "https://api.example.test"})
	require.NoError(t, err)
	assert.False(t, hidden.HasSecret(), "the hidden key is not stored")
	assert.Equal(t, models.CredentialNone, hidden.Credential())
	assert.Empty(t, hidden.BaseURL(), "the hidden base URL is not stored")
	assert.Len(t, repo.providers, 2)
}

// TestSwitchingToSubscriptionIgnoresTheHiddenFieldsOfTheAPIKind: a provider with API values switched to a subscription kind
// saves: the hidden key and base URL the form still submits are ignored, and the stored key is dropped.
func TestSwitchingToSubscriptionIgnoresTheHiddenFieldsOfTheAPIKind(t *testing.T) {
	for _, kind := range []models.ProviderKind{models.KindClaudeCode, models.KindCodex} {
		repo := newFakeRepo()
		openai, _ := seededProviders(t, repo)
		update := application.NewUpdateProvider(repo, repo)

		switched, err := update.Execute(context.Background(), openai.ID(), application.ProviderInput{
			Name: "Sub", Kind: kind, Secret: "sk-hidden", BaseURL: "https://elsewhere.example.test",
		})
		require.NoError(t, err, "%s: the hidden fields must not refuse the switch", kind)
		assert.Equal(t, kind, switched.Kind())
		assert.False(t, switched.HasSecret())
		assert.Equal(t, models.CredentialNone, switched.Credential())
		assert.Empty(t, switched.BaseURL())
		assert.Equal(t, switched, repo.providers[openai.ID()])
	}
}

// TestCreateClaudeCodeProviderRefusesAChosenToken: a token chosen for a subscription kind is refused by the domain, and nothing is
// stored. The editor never offers it for the kind, so it only comes from a stale hidden field, which the user must change first.
func TestCreateClaudeCodeProviderRefusesAChosenToken(t *testing.T) {
	repo := newFakeRepo()
	create := application.NewCreateProvider(repo, &sequenceIDs{})

	_, err := create.Execute(context.Background(), application.ProviderInput{Name: "Login", Kind: models.KindClaudeCode, Credential: models.CredentialToken})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Empty(t, repo.providers, "a refused create stores nothing")
}

// TestSwitchingAStoredTokenToSubscriptionIsRefusedUntilTheCredentialChanges: a stored token is not dropped by a switch to a
// subscription kind that still names the token. The switch is refused and the provider stays as it was; with the default key
// kind the switch saves and drops the token.
func TestSwitchingAStoredTokenToSubscriptionIsRefusedUntilTheCredentialChanges(t *testing.T) {
	repo := newFakeRepo()
	create := application.NewCreateProvider(repo, &sequenceIDs{})
	token, err := create.Execute(context.Background(), application.ProviderInput{Name: "Remote", Kind: models.KindOpenAI, Credential: models.CredentialToken, BaseURL: "https://api.example.test/v1", Secret: "tok-stored"})
	require.NoError(t, err)
	update := application.NewUpdateProvider(repo, repo)
	ctx := context.Background()

	_, err = update.Execute(ctx, token.ID(), application.ProviderInput{Name: "Remote", Kind: models.KindClaudeCode, Credential: models.CredentialToken})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Equal(t, token, repo.providers[token.ID()], "the refused switch stores nothing")

	switched, err := update.Execute(ctx, token.ID(), application.ProviderInput{Name: "Remote", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	assert.Equal(t, models.KindClaudeCode, switched.Kind())
	assert.False(t, switched.HasSecret(), "the stored token is dropped once the credential changed")
	assert.Equal(t, models.CredentialNone, switched.Credential())
}

// TestAChangedBaseURLStillRefusesTheStoredKey: the base URL protection of an API kind is kept: a stored key is not sent to a
// new endpoint, so a changed URL without a new key or a clear is refused and nothing is stored.
func TestAChangedBaseURLStillRefusesTheStoredKey(t *testing.T) {
	repo := newFakeRepo()
	create := application.NewCreateProvider(repo, &sequenceIDs{})
	keyed, err := create.Execute(context.Background(), application.ProviderInput{Name: "Keyed", Kind: models.KindOpenAI, BaseURL: "https://a.example.test/v1", Secret: "sk-keep"})
	require.NoError(t, err)
	update := application.NewUpdateProvider(repo, repo)

	_, err = update.Execute(context.Background(), keyed.ID(), application.ProviderInput{Name: "Keyed", Kind: models.KindOpenAI, BaseURL: "https://b.example.test/v1"})
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	assert.Equal(t, keyed, repo.providers[keyed.ID()], "the refused update stores nothing")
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
