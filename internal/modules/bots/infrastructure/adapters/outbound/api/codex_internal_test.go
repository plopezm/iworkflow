package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/clilogin"
	"iworkflow/internal/modules/bots/domain/models"
)

// containsSequence reports whether want appears as consecutive arguments of argv.
func containsSequence(argv []string, want []string) bool {
	for i := 0; i+len(want) <= len(argv); i++ {
		match := true
		for j := range want {
			if argv[i+j] != want[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// Every flag of a codex call is part of the boundary between a bot and the CLI.
func TestCodexArgvRunsReadOnlyEphemeralWithItsToolsOff(t *testing.T) {
	argv := codexArgv(codexArgs{Dir: "/tmp/work", OutFile: "/tmp/out.txt", Model: "gpt-5", Effort: "high"})

	for _, want := range [][]string{
		{"exec"}, {"--ephemeral"}, {"--ignore-user-config"}, {"--ignore-rules"}, {"--no-read-memories"}, {"--no-subagents"},
		{"--skip-git-repo-check"}, {"--sandbox=read-only"}, {"--web-search=disabled"}, {"--cd=/tmp/work"},
		{"--output-last-message=/tmp/out.txt"}, {"--model=gpt-5"}, {"--effort=high"},
	} {
		assert.True(t, containsSequence(argv, want), "%v is missing from %v", want, argv)
	}
	for _, feature := range codexDisabledFeatures {
		assert.True(t, containsSequence(argv, []string{"--disable=" + feature}), "feature %s is not disabled", feature)
	}
	assert.Equal(t, "-", argv[len(argv)-1], "the prompt is read from stdin")
}

// Model and effort are passed only when chosen: the CLI keeps its own default otherwise.
func TestCodexArgvLeavesModelAndEffortToTheCLIWhenNotChosen(t *testing.T) {
	argv := codexArgv(codexArgs{Dir: "/tmp/work", OutFile: "/tmp/out.txt"})

	for _, arg := range argv {
		assert.False(t, strings.HasPrefix(arg, "--model=") || strings.HasPrefix(arg, "--effort="), arg)
	}
}

// The environment keeps what finds the user's login and drops every API key and endpoint override.
func TestCodexEnvKeepsTheLoginAndDropsTheKeys(t *testing.T) {
	env := codexEnv([]string{
		"HOME=/h", "PATH=/p", "CODEX_HOME=/c", "XDG_CONFIG_HOME=/x", "OPENAI_API_KEY=sk", "CODEX_API_KEY=sk",
		"OPENAI_BASE_URL=http://x", "CODEX_ACCESS_TOKEN=t", "CLAUDE_CONFIG_DIR=/cc", "APP_ENV=dev",
	})

	assert.ElementsMatch(t, []string{"HOME=/h", "PATH=/p", "CODEX_HOME=/c", "XDG_CONFIG_HOME=/x"}, env)
}

// The status answer is the stderr of `codex login status`. Only a ChatGPT login is a subscription session: an API key login
// ("API key configured - ...") and the other kinds of login are readable and not connected. A line of noise does not hide the
// answer, and an answer with no line is unreadable.
func TestParseCodexStatusReadsTheStderrLine(t *testing.T) {
	cases := map[string]struct {
		answer   string
		loggedIn bool
		ok       bool
	}{
		"ChatGPT":        {answer: "Authentication is checked when you send a request.\nLogged in using ChatGPT\n", loggedIn: true, ok: true},
		"API key":        {answer: "API key configured - sk-...f3a9\nAuthentication is checked when you send a request.\n", loggedIn: false, ok: true},
		"access token":   {answer: "Logged in using access token\n", loggedIn: false, ok: true},
		"signed out":     {answer: "Not logged in\n", loggedIn: false, ok: true},
		"noise first":    {answer: "WARNING: noise\nNot logged in\n", loggedIn: false, ok: true},
		"empty":          {answer: "", ok: false},
		"something else": {answer: "something else\n", ok: false},
	}
	for name, tc := range cases {
		loggedIn, ok := parseCodexStatus([]byte(tc.answer))
		assert.Equal(t, tc.loggedIn, loggedIn, name)
		assert.Equal(t, tc.ok, ok, name)
	}
}

// An API key login is not a subscription session: the screen does not claim one, and the sign-in is offered.
func TestCodexProbeReadsAnAPIKeyLoginAsNotConnected(t *testing.T) {
	home := fakeCodexLogin(t)
	require.NoError(t, os.WriteFile(filepath.Join(home, "session"), []byte("apikey\n"), 0o600))
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	loggedIn, err := logins.Probe(context.Background(), models.KindCodex)

	require.NoError(t, err, "a readable status is a state, not a failure")
	assert.False(t, loggedIn)
}

// fakeCodexLogin installs the fake codex CLI as `codex` on the PATH of the test, with a temporary CODEX_HOME.
func fakeCodexLogin(t *testing.T) (home string) {
	t.Helper()
	fixture, err := filepath.Abs("../../../../../../../tests/fixtures/fake_codex.sh")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(fixture, filepath.Join(bin, "codex")))
	home = t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CODEX_HOME", home)
	return home
}

// Without a login the status is a state: signed out, not a failure.
func TestCodexProbeIsSignedOutWithoutALogin(t *testing.T) {
	fakeCodexLogin(t)
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	loggedIn, err := logins.Probe(context.Background(), models.KindCodex)

	require.NoError(t, err, "status 1 with 'Not logged in' is a state, not a failure")
	assert.False(t, loggedIn)
}

func TestCodexProbeIsSignedInWithALogin(t *testing.T) {
	home := fakeCodexLogin(t)
	require.NoError(t, os.WriteFile(filepath.Join(home, "session"), []byte("in\n"), 0o600))
	logins := NewSubscriptionLogins(clilogin.NewRunner())

	loggedIn, err := logins.Probe(context.Background(), models.KindCodex)

	require.NoError(t, err)
	assert.True(t, loggedIn)
}

// The sign-in runs `codex login` without a pasted code, shows the link, and ends when the browser approves it.
func TestCodexLoginShowsTheLinkAndFinishesWhenApproved(t *testing.T) {
	home := fakeCodexLogin(t)
	runner := clilogin.NewRunner()
	t.Cleanup(runner.Close)
	logins := NewSubscriptionLogins(runner)

	require.NoError(t, logins.Start(context.Background(), models.KindCodex))
	waitUntil(t, "the link", func() bool { return logins.Pending(models.KindCodex).URL != "" })
	pending := logins.Pending(models.KindCodex)
	assert.Equal(t, "https://auth.openai.com/oauth/authorize?state=fake", pending.URL)
	assert.False(t, pending.AcceptsCode, "codex takes no pasted code")

	require.NoError(t, os.WriteFile(filepath.Join(home, "approve"), []byte("1"), 0o600))
	waitUntil(t, "the sign-in to finish", func() bool { return !logins.Pending(models.KindCodex).Active })
	loggedIn, err := logins.Probe(context.Background(), models.KindCodex)
	require.NoError(t, err)
	assert.True(t, loggedIn)
}
