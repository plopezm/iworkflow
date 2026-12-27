package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/clilogin"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// fakeClaudeLogin is the stand-in CLI of the tests (tests/fixtures/fake_claude_login.sh), installed as `claude` in front of the
// PATH of the test, which the fake's own shell needs (grep, mkdir). HOME is a temporary folder, so the fake's state never
// reaches the user's login.
func fakeClaudeLogin(t *testing.T) (home string) {
	t.Helper()
	fixture, err := filepath.Abs("../../../../../../../tests/fixtures/fake_claude_login.sh")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(fixture, filepath.Join(bin, "claude")))
	home = t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	return home
}

// waitUntil polls the snapshot of the sign-in; the fake answers in milliseconds.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestProbeReadsLoggedInFromTheStatusAnswer(t *testing.T) {
	fakeClaudeLogin(t)
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	loggedIn, err := logins.Probe(context.Background(), models.KindClaudeCode)
	require.NoError(t, err)
	assert.True(t, loggedIn, "a fresh HOME is signed in")
}

func TestProbeReadsSignedOutEvenWhenTheCLIExitsNonZero(t *testing.T) {
	home := fakeClaudeLogin(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".fake-claude"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".fake-claude", "session"), []byte("out\n"), 0o600))
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	loggedIn, err := logins.Probe(context.Background(), models.KindClaudeCode)
	require.NoError(t, err, "a CLI with no login answers with status 1, which is a state, not a failure")
	assert.False(t, loggedIn)
}

func TestProbeWithoutTheCLIIsNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	_, err := logins.Probe(context.Background(), models.KindClaudeCode)
	assert.True(t, errors.Is(err, berrors.ErrCLINotInstalled), "got %v", err)
}

func TestProbeRefusesAnotherKind(t *testing.T) {
	fakeClaudeLogin(t)
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	_, err := logins.Probe(context.Background(), models.KindOpenAI)
	assert.ErrorIs(t, err, berrors.ErrInvalidProvider)
}

// TestSignInShowsTheLinkThenSignsInWithTheCode runs the whole sign-in against the fake: the link and the code field appear,
// a wrong code fails the sign-in, and the right one signs in.
func TestSignInShowsTheLinkThenSignsInWithTheCode(t *testing.T) {
	home := fakeClaudeLogin(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".fake-claude"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".fake-claude", "session"), []byte("out\n"), 0o600))
	runner := clilogin.NewRunner()
	t.Cleanup(runner.Close)
	logins := NewSubscriptionLogins(runner)

	require.NoError(t, logins.Start(context.Background(), models.KindClaudeCode))
	waitUntil(t, "the link and the code field", func() bool {
		view := logins.Pending(models.KindClaudeCode)
		return view.URL != "" && view.AcceptsCode
	})
	assert.Equal(t, "https://claude.ai/oauth/authorize?state=fake", logins.Pending(models.KindClaudeCode).URL)

	require.NoError(t, logins.SubmitCode(models.KindClaudeCode, "wrong"))
	waitUntil(t, "the failed sign-in", func() bool { return !logins.Pending(models.KindClaudeCode).Active })
	assert.True(t, logins.Pending(models.KindClaudeCode).Failed)

	require.NoError(t, logins.Start(context.Background(), models.KindClaudeCode))
	waitUntil(t, "the code field again", func() bool { return logins.Pending(models.KindClaudeCode).AcceptsCode })
	require.NoError(t, logins.SubmitCode(models.KindClaudeCode, "fake-code"))
	waitUntil(t, "the sign-in to finish", func() bool { return !logins.Pending(models.KindClaudeCode).Active })
	assert.False(t, logins.Pending(models.KindClaudeCode).Failed)

	loggedIn, err := logins.Probe(context.Background(), models.KindClaudeCode)
	require.NoError(t, err)
	assert.True(t, loggedIn)
}

func TestSecondSignInWhileOneRunsIsInProgress(t *testing.T) {
	fakeClaudeLogin(t)
	runner := clilogin.NewRunner()
	t.Cleanup(runner.Close)
	logins := NewSubscriptionLogins(runner)

	require.NoError(t, logins.Start(context.Background(), models.KindClaudeCode))
	err := logins.Start(context.Background(), models.KindClaudeCode)
	assert.True(t, errors.Is(err, berrors.ErrLoginInProgress), "got %v", err)
	require.NoError(t, logins.Cancel(models.KindClaudeCode))
	waitUntil(t, "the cancel", func() bool { return !logins.Pending(models.KindClaudeCode).Active })
	assert.True(t, errors.Is(logins.Cancel(models.KindClaudeCode), berrors.ErrLoginNotPending), "nothing is left to cancel")
}

func TestCodeIsRefusedWhenNoSignInWaitsForIt(t *testing.T) {
	fakeClaudeLogin(t)
	logins := NewSubscriptionLogins(clilogin.NewRunner())
	assert.True(t, errors.Is(logins.SubmitCode(models.KindClaudeCode, "x"), berrors.ErrLoginNotPending))
}

func TestStartWithoutTheCLIIsNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	logins := NewSubscriptionLogins(clilogin.NewRunner())
	assert.True(t, errors.Is(logins.Start(context.Background(), models.KindClaudeCode), berrors.ErrCLINotInstalled))
	assert.False(t, logins.Pending(models.KindClaudeCode).Active)
}
