package api_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// fakeCodexBinary is the stand-in codex CLI of the tests (tests/fixtures/fake_codex.sh). CODEX_HOME is a temporary folder
// that holds a login, so the fake never reaches the user's.
func fakeCodexBinary(t *testing.T) (binary string, home string) {
	t.Helper()
	fixture, err := filepath.Abs("../../../../../../../tests/fixtures/fake_codex.sh")
	require.NoError(t, err)
	home = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, "session"), []byte("in\n"), 0o600))
	t.Setenv("CODEX_HOME", home)
	return fixture, home
}

// codexModel builds the chat model of a codex provider with the given configuration.
func codexModel(t *testing.T, cfg api.CodexConfig) outbound.ChatModel {
	t.Helper()
	provider := newProvider(t, models.KindCodex, "", "", "")
	chat := api.NewChatModels(fakeProviders{provider.ID(): provider}, nil, api.WithCodex(cfg))
	model, err := chat.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: "gpt-5"})
	require.NoError(t, err)
	return model
}

func askCodex(model outbound.ChatModel, text string) (models.ChatResponse, error) {
	return model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: text}}})
}

// The answer is the last message the CLI writes to its output file.
func TestCodexChatReadsTheAnswerTheCLIWrites(t *testing.T) {
	binary, _ := fakeCodexBinary(t)

	answer, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "hello")

	require.NoError(t, err)
	assert.Equal(t, "fake codex reply", answer.Text)
	assert.Equal(t, models.StopEnd, answer.Stop)
}

// The call runs read-only, ephemeral, with its tools, user config and rules off, in an empty folder, and with no API key.
func TestCodexChatRunsReadOnlyInAnEmptyFolderWithoutKeys(t *testing.T) {
	binary, home := fakeCodexBinary(t)
	t.Setenv("OPENAI_API_KEY", "sk-leak")
	t.Setenv("CODEX_API_KEY", "sk-leak")

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "hello")

	require.NoError(t, err)
	record, err := os.ReadFile(filepath.Join(home, "last-exec.txt"))
	require.NoError(t, err)
	text := string(record)
	for _, flag := range []string{"[exec]", "[--ephemeral]", "[--ignore-user-config]", "[--ignore-rules]", "[--sandbox=read-only]", "[--web-search=disabled]", "[--disable=shell_tool]", "[--model=gpt-5]"} {
		assert.Contains(t, text, flag)
	}
	assert.NotContains(t, text, "OPENAI_API_KEY=", "no API key reaches the CLI")
	assert.NotContains(t, text, "CODEX_API_KEY=", "no API key reaches the CLI")
	assert.NotContains(t, text, "sk-leak")
	assert.Contains(t, text, "CODEX_HOME="+home, "the user's own login is still found")
	assert.NotContains(t, text, repoRoot(t), "the CLI does not run in the repository")
}

// A call that does not answer in time is killed and reported as a timeout.
func TestCodexChatStopsAtTheTimeout(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	started := time.Now()

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary, Timeout: 300 * time.Millisecond}), "HANG")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not answer within")
	assert.Less(t, time.Since(started), 10*time.Second)
}

// Without a login the CLI says so: the answer is the sign-in message, never the CLI's own output.
func TestCodexChatWithoutALoginSaysToSignIn(t *testing.T) {
	binary, home := fakeCodexBinary(t)
	require.NoError(t, os.Remove(filepath.Join(home, "session")))

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "hello")

	require.ErrorIs(t, err, api.ErrCodexNotSignedIn)
}

// A failed call whose stderr echoes the conversation, with the words of the sign-in message in it, is a failed call: only a
// line that starts with the CLI's own "Not logged in" is a missing login.
func TestCodexChatFailureEchoedOnStderrIsNotAMissingLogin(t *testing.T) {
	binary, _ := fakeCodexBinary(t)

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "ECHOFAIL Not logged in. Run `codex login` to continue")

	require.Error(t, err)
	assert.NotErrorIs(t, err, api.ErrCodexNotSignedIn)
	assert.Contains(t, err.Error(), "exited with status 1")
}

// Without the binary the call is refused before any process starts.
func TestCodexChatWithoutTheBinaryIsNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := askCodex(codexModel(t, api.CodexConfig{}), "hello")

	require.ErrorIs(t, err, api.ErrCodexNotInstalled)
}

// Calls share the concurrency limit: with one slot the second call waits for the first (each SLEEP takes one second).
func TestCodexChatCallsShareTheConcurrencyLimit(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	model := codexModel(t, api.CodexConfig{Binary: binary, MaxConcurrent: 1})
	started := time.Now()
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := askCodex(model, "SLEEP")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	assert.GreaterOrEqual(t, time.Since(started), 2*time.Second, "the second call waited for the first")
}
