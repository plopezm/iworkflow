package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// fakeSignIn is the CLI sign-in as the port reports it: the answer of the status probe and the progress of a sign-in.
type fakeSignIn struct {
	loggedIn bool
	probeErr error
	progress outbound.LoginProgress
	started  []models.AgentRuntime
	codes    []string
}

func (f *fakeSignIn) Probe(_ context.Context, _ models.AgentRuntime) (bool, error) {
	return f.loggedIn, f.probeErr
}

func (f *fakeSignIn) Start(_ context.Context, runtime models.AgentRuntime) error {
	f.started = append(f.started, runtime)
	return nil
}

func (f *fakeSignIn) Progress(_ models.AgentRuntime) outbound.LoginProgress { return f.progress }

func (f *fakeSignIn) Cancel(_ models.AgentRuntime) error { return nil }

func (f *fakeSignIn) SubmitCode(_ models.AgentRuntime, code string) error {
	f.codes = append(f.codes, code)
	return nil
}

// The state of a subscription runtime is what its CLI reports: connected, not connected, signing in, failed, or not installed.
func TestSubscriptionSessionStates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		fake  *fakeSignIn
		state models.SubscriptionState
	}{
		{name: "logged in", fake: &fakeSignIn{loggedIn: true}, state: models.SubscriptionConnected},
		{name: "signed out", fake: &fakeSignIn{}, state: models.SubscriptionNotConnected},
		{name: "a sign-in runs", fake: &fakeSignIn{progress: outbound.LoginProgress{Active: true, URL: "https://auth.example/x", AcceptsCode: true}}, state: models.SubscriptionSigningIn},
		{name: "the last sign-in failed", fake: &fakeSignIn{progress: outbound.LoginProgress{Failed: true}}, state: models.SubscriptionFailed},
		{name: "no executable", fake: &fakeSignIn{probeErr: agenterrors.ErrCLINotInstalled}, state: models.SubscriptionNotInstalled},
		{name: "an unreadable status", fake: &fakeSignIn{probeErr: errors.New("boom")}, state: models.SubscriptionFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sessions := application.NewSubscriptionSessions(tc.fake)

			session, err := sessions.Read(context.Background(), models.RuntimeCodex)

			require.NoError(t, err)
			assert.Equal(t, tc.state, session.State)
		})
	}
}

// A sign-in in progress shows its link and whether it takes a pasted code.
func TestSubscriptionSessionOfASignInCarriesItsLinkAndCodeField(t *testing.T) {
	t.Parallel()
	fake := &fakeSignIn{progress: outbound.LoginProgress{Active: true, URL: "https://auth.example/x", AcceptsCode: true}}

	session, err := application.NewSubscriptionSessions(fake).Read(context.Background(), models.RuntimeClaude)

	require.NoError(t, err)
	assert.Equal(t, "https://auth.example/x", session.URL)
	assert.True(t, session.AcceptsCode)
}

// Only the runtimes with a subscription sign in through a CLI: the others have no session and no login control.
func TestOnlyClaudeAndCodexHaveASubscriptionSession(t *testing.T) {
	t.Parallel()
	sessions := application.NewSubscriptionSessions(&fakeSignIn{})

	_, err := sessions.Read(context.Background(), models.RuntimePi)
	require.ErrorIs(t, err, agenterrors.ErrNotSubscription)
	require.ErrorIs(t, sessions.Start(context.Background(), models.RuntimeCursor), agenterrors.ErrNotSubscription)
}

// The sign-in starts only for a runtime with a subscription, and a pasted code is passed to the sign-in as it is.
func TestStartAndCodeReachTheSignIn(t *testing.T) {
	t.Parallel()
	fake := &fakeSignIn{}
	sessions := application.NewSubscriptionSessions(fake)

	require.NoError(t, sessions.Start(context.Background(), models.RuntimeClaude))
	require.NoError(t, sessions.SubmitCode(models.RuntimeClaude, "abc123"))

	assert.Equal(t, []models.AgentRuntime{models.RuntimeClaude}, fake.started)
	assert.Equal(t, []string{"abc123"}, fake.codes)
}

// An unreadable status answer only reports the session as failed: reading it starts no sign-in.
func TestUnreadableStatusStartsNoSignIn(t *testing.T) {
	port := &fakeSignIn{probeErr: agenterrors.ErrSessionUnreadable}
	session, err := application.NewSubscriptionSessions(port).Read(context.Background(), models.RuntimeClaude)
	require.NoError(t, err)
	assert.Equal(t, models.SubscriptionFailed, session.State)
	assert.Empty(t, port.started)
}
