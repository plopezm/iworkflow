package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fakeLogins is the CLI of the sign-in tests: its login, its pending sign-in and its errors are set by each test.
type fakeLogins struct {
	loggedIn   bool
	probeErr   error
	startErr   error
	pending    outbound.LoginSnapshot
	starts     int
	cancels    int
	cancelErr  error
	codes      []string
	submitErr  error
	probeCalls int
}

func (f *fakeLogins) Probe(_ context.Context, _ models.ProviderKind) (bool, error) {
	f.probeCalls++
	return f.loggedIn, f.probeErr
}

func (f *fakeLogins) Start(_ context.Context, _ models.ProviderKind) error {
	if f.startErr != nil {
		return f.startErr
	}
	f.starts++
	f.pending = outbound.LoginSnapshot{Active: true, URL: "https://claude.ai/oauth/authorize?state=x", AcceptsCode: true}
	return nil
}

func (f *fakeLogins) Pending(_ models.ProviderKind) outbound.LoginSnapshot { return f.pending }

func (f *fakeLogins) Cancel(_ models.ProviderKind) error {
	f.cancels++
	if f.cancelErr != nil {
		return f.cancelErr
	}
	f.pending = outbound.LoginSnapshot{}
	return nil
}

func (f *fakeLogins) SubmitCode(_ models.ProviderKind, code string) error {
	if f.submitErr != nil {
		return f.submitErr
	}
	f.codes = append(f.codes, code)
	return nil
}

// claudeCodeProvider stores a claude-code provider and returns its id.
func claudeCodeProvider(t *testing.T, repo *fakeRepo) string {
	t.Helper()
	provider, err := application.NewCreateProvider(repo, &sequenceIDs{}).Execute(context.Background(),
		application.ProviderInput{Name: "Claude", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	return provider.ID()
}

// TestSavingASubscriptionProviderWithNoSessionStartsTheSignIn: the save starts the CLI login by itself.
func TestSavingASubscriptionProviderWithNoSessionStartsTheSignIn(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{}

	require.NoError(t, application.NewEnsureSubscriptionLogin(repo, logins).Execute(context.Background(), id))
	assert.Equal(t, 1, logins.starts)
}

// TestALoggedInCLIStartsNothing: a session that is already there is never replaced by a new sign-in.
func TestALoggedInCLIStartsNothing(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{loggedIn: true}

	require.NoError(t, application.NewEnsureSubscriptionLogin(repo, logins).Execute(context.Background(), id))
	assert.Equal(t, 0, logins.starts)
}

// TestAProviderOfAnotherKindIsLeftAlone: the API kinds never touch a CLI.
func TestAProviderOfAnotherKindIsLeftAlone(t *testing.T) {
	repo := newFakeRepo()
	openai, _ := seededProviders(t, repo)
	logins := &fakeLogins{}

	require.NoError(t, application.NewEnsureSubscriptionLogin(repo, logins).Execute(context.Background(), openai.ID()))
	assert.Equal(t, 0, logins.starts)
	assert.Equal(t, 0, logins.probeCalls)
}

// TestAMissingCLIIsAStateNotAnError: the save is kept, and the session says the CLI is not installed.
func TestAMissingCLIIsAStateNotAnError(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{probeErr: berrors.ErrCLINotInstalled}

	require.NoError(t, application.NewEnsureSubscriptionLogin(repo, logins).Execute(context.Background(), id))
	session, err := application.NewSubscriptionStatus(repo, logins).Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionNotInstalled, session.State)
	assert.Equal(t, 0, logins.starts)
}

// TestStatusReportsTheSigningInStateWithItsLinkAndCodeField.
func TestStatusReportsTheSigningInStateWithItsLinkAndCodeField(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{pending: outbound.LoginSnapshot{Active: true, URL: "https://claude.ai/x", AcceptsCode: true}}

	session, err := application.NewSubscriptionStatus(repo, logins).Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionSigningIn, session.State)
	assert.Equal(t, "https://claude.ai/x", session.URL)
	assert.True(t, session.AcceptsCode)
}

// TestStatusReportsFailedAfterAFailedSignInAndNotConnectedOtherwise.
func TestStatusReportsFailedAfterAFailedSignInAndNotConnectedOtherwise(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	status := application.NewSubscriptionStatus(repo, &fakeLogins{pending: outbound.LoginSnapshot{Failed: true}})

	session, err := status.Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionFailed, session.State)

	session, err = application.NewSubscriptionStatus(repo, &fakeLogins{}).Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionNotConnected, session.State)

	session, err = application.NewSubscriptionStatus(repo, &fakeLogins{loggedIn: true}).Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionConnected, session.State)
}

// TestStartWhileSigningInKeepsOneSignIn: at most one sign-in per CLI; a second start answers the running one.
func TestStartWhileSigningInKeepsOneSignIn(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{}
	start := application.NewStartSubscriptionLogin(repo, logins)

	session, err := start.Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionSigningIn, session.State)

	startErr := berrors.ErrLoginInProgress
	logins.startErr = startErr
	session, err = start.Execute(context.Background(), id)
	require.NoError(t, err, "a sign-in that runs is the answer, not an error")
	assert.Equal(t, models.SubscriptionSigningIn, session.State)
}

// TestCancelWithNothingRunningAnswersTheSession.
func TestCancelWithNothingRunningAnswersTheSession(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{cancelErr: berrors.ErrLoginNotPending}

	session, err := application.NewCancelSubscriptionLogin(repo, logins).Execute(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionNotConnected, session.State)
}

// TestSubmitCodeRefusedWhenNotWaitingNeverEchoesTheCode.
func TestSubmitCodeRefusedWhenNotWaitingNeverEchoesTheCode(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{submitErr: berrors.ErrCodeNotAccepted}

	_, err := application.NewSubmitSubscriptionCode(repo, logins).Execute(context.Background(), id, "SECRET-CODE-123")
	require.Error(t, err)
	assert.True(t, errors.Is(err, berrors.ErrCodeNotAccepted))
	assert.NotContains(t, err.Error(), "SECRET-CODE-123")
}

// TestSubmitCodeSendsTheCodeWhileWaiting.
func TestSubmitCodeSendsTheCodeWhileWaiting(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{pending: outbound.LoginSnapshot{Active: true, AcceptsCode: true}}

	_, err := application.NewSubmitSubscriptionCode(repo, logins).Execute(context.Background(), id, "abc")
	require.NoError(t, err)
	assert.Equal(t, []string{"abc"}, logins.codes)
}

// TestSubscriptionUseCasesRefuseAnotherKindAndAMissingProvider.
func TestSubscriptionUseCasesRefuseAnotherKindAndAMissingProvider(t *testing.T) {
	repo := newFakeRepo()
	openai, _ := seededProviders(t, repo)
	logins := &fakeLogins{}

	_, err := application.NewSubscriptionStatus(repo, logins).Execute(context.Background(), openai.ID())
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
	_, err = application.NewStartSubscriptionLogin(repo, logins).Execute(context.Background(), "missing")
	assert.ErrorIs(t, err, berrors.ErrProviderNotFound)
}

// TestAnUnreadableStatusStartsNothingOnSave: a status that cannot be read is not a missing login, so the save starts no sign-in.
func TestAnUnreadableStatusStartsNothingOnSave(t *testing.T) {
	repo := newFakeRepo()
	id := claudeCodeProvider(t, repo)
	logins := &fakeLogins{probeErr: berrors.ErrSessionUnreadable}

	require.NoError(t, application.NewEnsureSubscriptionLogin(repo, logins).Execute(context.Background(), id))
	assert.Equal(t, 0, logins.starts)
}

// TestCodexProviderSavedWithNoSessionStartsTheSignIn: the codex kind is a subscription kind like claude-code.
func TestCodexProviderSavedWithNoSessionStartsTheSignIn(t *testing.T) {
	repo := newFakeRepo()
	provider, err := application.NewCreateProvider(repo, &sequenceIDs{}).Execute(context.Background(),
		application.ProviderInput{Name: "Codex", Kind: models.KindCodex})
	require.NoError(t, err)
	logins := &fakeLogins{}

	require.NoError(t, application.NewEnsureSubscriptionLogin(repo, logins).Execute(context.Background(), provider.ID()))
	assert.Equal(t, 1, logins.starts)
}

// TestCodexProviderStoresNoSecret: a key or base URL in the hidden fields of a codex provider is ignored, as for claude-code;
// nothing of it is stored.
func TestCodexProviderStoresNoSecret(t *testing.T) {
	repo := newFakeRepo()
	provider, err := application.NewCreateProvider(repo, &sequenceIDs{}).Execute(context.Background(),
		application.ProviderInput{Name: "Codex", Kind: models.KindCodex, Secret: "sk-test", BaseURL: "https://x.example.test"})
	require.NoError(t, err)
	assert.False(t, provider.HasSecret())
	assert.Empty(t, provider.BaseURL())
	assert.Equal(t, models.CredentialNone, provider.Credential())
}
