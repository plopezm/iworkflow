//go:build unix

package clilogin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeCLI is a shell stand-in for a vendor CLI. The tests never run a real one.
const fakeCLI = `#!/bin/sh
case "$1" in
  login)
    printf 'Opening browser to sign in...\nIf the browser did not open, visit:\nhttps://example.test/oauth?state=abc\nPaste code here if prompted > '
    read -r code || exit 2
    if [ "$code" = "good" ]; then exit 0; fi
    exit 1 ;;
  quiet) printf 'no prompt here\n'; sleep 30 ;;
  hang) sleep 30 ;;
  fail) exit 3 ;;
  status) printf '{"loggedIn":true,"email":"someone@example.test"}\n'; exit 0 ;;
  statusfail) printf '{"loggedIn":false}\n'; exit 1 ;;
  garbage) printf 'not json at all'; exit 1 ;;
  warn) printf "warning: an update is available\n" >&2; printf '{"loggedIn":true}\n'; exit 0 ;;
esac
exit 9
`

func writeFakeCLI(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-cli")
	require.NoError(t, os.WriteFile(path, []byte(fakeCLI), 0o700))
	return path
}

func spec(binary string, key string, arg string) Spec {
	return Spec{Key: key, Binary: binary, Args: []string{arg}, Env: os.Environ(), Timeout: 10 * time.Second, CodePrompt: "Paste code here"}
}

// waitFor polls until the condition holds. It only waits for the runner's own goroutines, so the bound is generous.
func waitFor(t *testing.T, what string, cond func() bool) {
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

func TestLoginShowsTheURLAndAcceptsTheCodeThenFinishesDone(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	require.NoError(t, runner.Start(spec(writeFakeCLI(t), "claude", "login")))

	waitFor(t, "the URL and the code prompt", func() bool {
		snap := runner.Snapshot("claude")
		return snap.URL != "" && snap.AcceptsCode
	})
	snap := runner.Snapshot("claude")
	assert.True(t, snap.Active)
	assert.Equal(t, "https://example.test/oauth?state=abc", snap.URL)

	require.NoError(t, runner.SubmitCode("claude", "good"))
	waitFor(t, "the login to finish", func() bool { return !runner.Snapshot("claude").Active })
	assert.Equal(t, OutcomeDone, runner.Snapshot("claude").Outcome)
}

func TestSecondLoginForTheSameCLIIsBusy(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	binary := writeFakeCLI(t)
	require.NoError(t, runner.Start(spec(binary, "claude", "login")))

	err := runner.Start(spec(binary, "claude", "login"))
	assert.True(t, errors.Is(err, ErrBusy), "got %v", err)
	require.NoError(t, runner.Cancel("claude"))
}

func TestOtherCLIsHaveTheirOwnLogin(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	binary := writeFakeCLI(t)
	require.NoError(t, runner.Start(spec(binary, "claude", "login")))
	require.NoError(t, runner.Start(spec(binary, "codex", "login")), "a second CLI may log in at the same time")
	require.NoError(t, runner.Cancel("claude"))
	require.NoError(t, runner.Cancel("codex"))
}

func TestCancelEndsTheLoginAndRecordsCanceled(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	require.NoError(t, runner.Start(spec(writeFakeCLI(t), "claude", "hang")))
	require.NoError(t, runner.Cancel("claude"))

	waitFor(t, "the cancel", func() bool { return !runner.Snapshot("claude").Active })
	assert.Equal(t, OutcomeCanceled, runner.Snapshot("claude").Outcome)
	assert.True(t, errors.Is(runner.Cancel("claude"), ErrNotActive), "nothing is left to cancel")
}

func TestTimeoutEndsTheLoginAndRecordsTimedOut(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	short := spec(writeFakeCLI(t), "claude", "hang")
	short.Timeout = 200 * time.Millisecond
	require.NoError(t, runner.Start(short))

	waitFor(t, "the timeout", func() bool { return !runner.Snapshot("claude").Active })
	assert.Equal(t, OutcomeTimedOut, runner.Snapshot("claude").Outcome)
}

func TestWrongCodeAndExitFailureRecordFailed(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	require.NoError(t, runner.Start(spec(writeFakeCLI(t), "claude", "login")))
	waitFor(t, "the code prompt", func() bool { return runner.Snapshot("claude").AcceptsCode })
	require.NoError(t, runner.SubmitCode("claude", "wrong"))

	waitFor(t, "the failure", func() bool { return !runner.Snapshot("claude").Active })
	assert.Equal(t, OutcomeFailed, runner.Snapshot("claude").Outcome)
}

func TestStartLeavesTheFailureOfTheLastStartUntilTheNextOne(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	require.NoError(t, runner.Start(spec(writeFakeCLI(t), "claude", "fail")))
	waitFor(t, "the failure", func() bool { return !runner.Snapshot("claude").Active })
	assert.Equal(t, OutcomeFailed, runner.Snapshot("claude").Outcome)
}

func TestSubmitCodeRefusedWhenTheCLIAsksForNone(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	require.NoError(t, runner.Start(spec(writeFakeCLI(t), "claude", "quiet")))
	waitFor(t, "the output", func() bool { return runner.Snapshot("claude").Active })

	assert.True(t, errors.Is(runner.SubmitCode("claude", "good"), ErrNoCodePrompt))
	assert.True(t, errors.Is(runner.SubmitCode("missing", "good"), ErrNotActive))
	require.NoError(t, runner.Cancel("claude"))
}

func TestCloseEndsEveryLoginAndRefusesNewOnes(t *testing.T) {
	runner := NewRunner()
	binary := writeFakeCLI(t)
	require.NoError(t, runner.Start(spec(binary, "claude", "hang")))

	runner.Close()
	assert.False(t, runner.Snapshot("claude").Active)
	assert.True(t, errors.Is(runner.Start(spec(binary, "claude", "login")), ErrClosed))
}

func TestOutputReturnsStdoutEvenWhenTheCLIExitsNonZero(t *testing.T) {
	binary := writeFakeCLI(t)
	env := os.Environ()

	out, err := Output(context.Background(), binary, []string{"statusfail"}, env, 10*time.Second)
	require.Error(t, err, "a non-zero exit is reported")
	assert.Contains(t, string(out), `"loggedIn":false`)

	out, err = Output(context.Background(), binary, []string{"status"}, env, 10*time.Second)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"loggedIn":true`)
}

func TestOutputStopsAtTheTimeout(t *testing.T) {
	_, err := Output(context.Background(), writeFakeCLI(t), []string{"hang"}, os.Environ(), 200*time.Millisecond)
	require.Error(t, err)
}

// TestOutputReturnsOnlyStdout: a warning the CLI writes to stderr never reaches the answer, so the JSON of a status probe
// still parses.
// A CLI that answers on stderr (codex login status) is read with OutputStderr; Output keeps stdout only.
func TestOutputStderrReturnsTheAnswerThatTheCLIPrintsOnStderr(t *testing.T) {
	args := []string{"-c", "printf 'Not logged in\n' >&2; exit 1"}

	onStderr, err := OutputStderr(context.Background(), "/bin/sh", args, os.Environ(), 10*time.Second)
	require.Error(t, err, "a non-zero exit is still reported next to the answer")
	assert.Equal(t, "Not logged in\n", string(onStderr))

	onStdout, _ := Output(context.Background(), "/bin/sh", args, os.Environ(), 10*time.Second)
	assert.Empty(t, onStdout)
}

func TestOutputReturnsOnlyStdout(t *testing.T) {
	out, err := Output(context.Background(), writeFakeCLI(t), []string{"warn"}, os.Environ(), 10*time.Second)
	require.NoError(t, err)
	assert.Equal(t, "{\"loggedIn\":true}\n", string(out))
}

// The authorization URL can arrive split over several writes: the first piece is not the answer.
func TestURLSplitAcrossWritesIsReadWhole(t *testing.T) {
	l := &login{}
	s := &scanner{l: l}
	_, _ = s.Write([]byte("visit https://claude.ai/oa"))
	_, _ = s.Write([]byte("uth/authorize?state=abc\n"))

	url, _ := l.view()
	assert.Equal(t, "https://claude.ai/oauth/authorize?state=abc", url)
}

// The URL is the same whatever write boundary splits it: every split point, and one byte per write, read the whole URL.
func TestURLSplitAtEveryByteIsReadWhole(t *testing.T) {
	const want = "https://claude.ai/oauth/authorize?state=abc&code_challenge=xyz"
	line := "Visit " + want + "\n"
	for cut := 1; cut < len(line); cut++ {
		l := &login{}
		s := &scanner{l: l}
		_, _ = s.Write([]byte(line[:cut]))
		_, _ = s.Write([]byte(line[cut:]))
		url, _ := l.view()
		assert.Equal(t, want, url, "cut at byte %d", cut)
	}
	l := &login{}
	s := &scanner{l: l}
	for i := range len(line) {
		_, _ = s.Write([]byte{line[i]})
	}
	url, _ := l.view()
	assert.Equal(t, want, url, "one byte per write")
}

// Cancel answers only once the login is gone: a status read right after it never says the sign-in still runs.
func TestCancelIsDoneWhenItReturns(t *testing.T) {
	runner := NewRunner()
	t.Cleanup(runner.Close)
	for round := 0; round < 20; round++ {
		require.NoError(t, runner.Start(spec(writeFakeCLI(t), "claude", "hang")))
		require.NoError(t, runner.Cancel("claude"))
		assert.False(t, runner.Snapshot("claude").Active, "round %d: the login still reads as running after Cancel", round)
	}
}
