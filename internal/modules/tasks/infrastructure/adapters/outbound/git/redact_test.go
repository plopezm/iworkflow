package git

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Git output can carry a remote URL with its credentials: the userinfo and the token-like query values never reach a log
// line or an error text, and the rest of the text is kept.
func TestRedactRemoteTextHidesURLUserinfoAndTokenQueries(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"userinfo with password":            "fatal: unable to access 'https://deploy:S3cret@git.example.test/r.git/': Could not resolve host",
		"userinfo name only":                "https://octocat@host/x",
		"token query value":                 "https://h/x.git?access_token=QTOK&ref=main",
		"api key before a fragment":         "https://h/x?ref=main&api_key=K1#frag",
		"unescaped slash in password":       "fatal: unable to access 'https://deploy:S3/cret@git.example.test/r.git/': Could not resolve host",
		"scp style user and password":       "fatal: 'deploy:S3cret@git.example.test:org/repo.git' not found",
		"cookie bearer and session":         "https://h/x?cookie=C1&bearer=B1&sessionid=S1&ref=main",
		"no credentials":                    "remote: Password authentication not supported; see https://h/docs",
		"scp style without a password":      "remote: git@github.com:org/repo.git",
		"plain repository":                  "fatal: repository 'https://h/x.git/' not found",
		"quotes in password":                `fatal: unable to access 'https://deploy:S3'cr"et@h/r.git/': no`,
		"quote in scp password":             "fatal: 'deploy:S3'cret@h:org/repo.git' not found",
		"at sign in a token query":          "https://h/x.git?access_token=ab@cd&ref=main",
		"at sign in a token, with userinfo": "https://deploy:p@ss@h/x?token=a@b",
		"question mark in password":         "fatal: unable to access 'https://deploy:S3?cr@h/r.git/': no",
		"slash in password, query":          "https://deploy:S3/cr@h/x?ref=main",
		"at sign in a token and a fragment": "https://h/x?password=p@w#top",
	}
	want := map[string]string{
		"userinfo with password":            "fatal: unable to access 'https://***@git.example.test/r.git/': Could not resolve host",
		"userinfo name only":                "https://***@host/x",
		"token query value":                 "https://h/x.git?access_token=***&ref=main",
		"api key before a fragment":         "https://h/x?ref=main&api_key=***#frag",
		"unescaped slash in password":       "fatal: unable to access 'https://***@git.example.test/r.git/': Could not resolve host",
		"scp style user and password":       "fatal: '***@git.example.test:org/repo.git' not found",
		"cookie bearer and session":         "https://h/x?cookie=***&bearer=***&sessionid=***&ref=main",
		"no credentials":                    "remote: Password authentication not supported; see https://h/docs",
		"scp style without a password":      "remote: git@github.com:org/repo.git",
		"plain repository":                  "fatal: repository 'https://h/x.git/' not found",
		"quotes in password":                "fatal: unable to access 'https://***@h/r.git/': no",
		"quote in scp password":             "fatal: '***@h:org/repo.git' not found",
		"at sign in a token query":          "https://h/x.git?access_token=***&ref=main",
		"at sign in a token, with userinfo": "https://***@h/x?token=***",
		"question mark in password":         "fatal: unable to access 'https://***@h/r.git/': no",
		"slash in password, query":          "https://***@h/x?ref=main",
		"at sign in a token and a fragment": "https://h/x?password=***#top",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, want[name], redactRemoteText(text))
		})
	}
}

// A remote call cancelled by its parent is returned as it was cancelled, so callers still see the cancel, and its text is
// redacted like every other error of the refresh.
func TestRefreshCauseKeepsTheCancelAndRedactsTheText(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cause := fmt.Errorf("ls-remote origin: https://deploy:S3cret@h/x.git: %w", context.Canceled)

	err := refreshCause(ctx, cause, "origin", "main")

	require.ErrorIs(t, err, context.Canceled)
	require.NotContains(t, err.Error(), "S3cret")
}

// The start path and the branch listing refresh remotes with git directly. A git that echoes the URL it failed on (older
// versions, or a message that is not anonymized) must not leak the credentials of the remote into the error the caller logs
// or shows. The wrapper makes fetch fail with such a message, as installRemoteErrorShim documents.
func TestRefreshOfARemoteWithCredentialsNeverReturnsThem(t *testing.T) {
	repo := isolatedRepo(t)
	const secret = "S3cretOriginToken"
	const querySecret = "QueryOriginToken99"
	remoteURL := "https://deploy:" + secret + "@git.example.test/org/repo.git?access_token=" + querySecret
	runGitIn(t, repo, "remote", "add", "origin", remoteURL)
	runGitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	t.Setenv("IWF_TEST_REMOTE_STDERR", "fatal: unable to access '"+remoteURL+"': Could not resolve host: git.example.test")
	installRemoteErrorShim(t)
	adapter, err := NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)

	all := adapter.RefreshRemotes(t.Context(), repo)
	require.Error(t, all)
	base := adapter.refreshRemoteBase(t.Context(), repo, "origin/main")
	require.Error(t, base)

	for name, refreshErr := range map[string]error{"RefreshRemotes": all, "refreshRemoteBase": base} {
		for _, leaked := range []string{secret, querySecret} {
			assert.NotContains(t, refreshErr.Error(), leaked, "%s must not return the credentials of the remote", name)
		}
	}
}
