package claude_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/claude"
)

const (
	smokeEnv      = "IWF_BTW_SMOKE_CLAUDE"
	smokeTimeout  = 3 * time.Minute
	smokeBaseline = "Recuerda la palabra secreta: MANZANA. Responde solo OK."
)

// TestBtwSmokeAgainstTheRealClaude is an opt-in smoke test: it spends a few tokens on the installed claude CLI.
// Run it with IWF_BTW_SMOKE_CLAUDE=1 (optionally IWF_CLAUDE_BIN). It proves, end to end, that a btw fork sees the
// session of the folder, streams its answer, forgets earlier btw questions and leaves the main session untouched.
func TestBtwSmokeAgainstTheRealClaude(t *testing.T) {
	if os.Getenv(smokeEnv) == "" {
		t.Skipf("set %s=1 to run the smoke test against the real claude CLI", smokeEnv)
	}
	program := os.Getenv("IWF_CLAUDE_BIN")
	if program == "" {
		program = "claude"
	}
	path, err := exec.LookPath(program)
	require.NoError(t, err, "claude binary not found")

	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), smokeTimeout)
	defer cancel()

	// The main session: the folder's most recent conversation, which `--continue` resumes.
	out := runClaude(ctx, t, path, dir, "-p", "--model", "claude-haiku-5-5", smokeBaseline)
	require.NotEmpty(t, strings.TrimSpace(out), "the main session produced no answer")

	adapter := claude.NewStreamRuntimeAdapter(path)
	taskID, err := models.NewTaskID()
	require.NoError(t, err)

	first := ask(ctx, t, adapter, taskID, dir, "btw: ¿cuál era la palabra secreta? Además apunta que mi color favorito es AZUL.")
	assert.Contains(t, strings.ToUpper(first.answer), "MANZANA", "the fork must see the context of the main session")
	assert.Equal(t, models.BtwDone, first.terminal.Kind, "the answer must end with BtwDone: %q", first.terminal.Text)
	assert.NotEmpty(t, first.deltas, "the answer must stream at least one delta")

	second := ask(ctx, t, adapter, taskID, dir, "btw: ¿cuál es mi color favorito? Si no lo sabes, responde exactamente NO SE.")
	assert.NotContains(t, strings.ToUpper(second.answer), "AZUL", "a second fork must not see what the first btw said")

	// The main conversation must not remember any btw.
	summary := runClaude(ctx, t, path, dir, "-p", "--model", "claude-haiku-5-5", "--continue",
		"Resume en una frase de qué hemos hablado. Si no sabes mi color favorito, no lo menciones.")
	assert.NotContains(t, strings.ToUpper(summary), "AZUL", "the main session must not carry the btw conversation")
}

type smokeAnswer struct {
	deltas   []string
	answer   string
	terminal models.BtwEvent
}

func ask(ctx context.Context, t *testing.T, adapter *claude.StreamRuntimeAdapter, id models.TaskID, dir, text string) smokeAnswer {
	t.Helper()
	question, err := models.NewBtwQuestion(text)
	require.NoError(t, err)
	var (
		mu  sync.Mutex
		got smokeAnswer
	)
	require.NoError(t, adapter.Ask(ctx, id, dir, "", question, func(event models.BtwEvent) {
		mu.Lock()
		defer mu.Unlock()
		if event.Kind == models.BtwDelta {
			got.deltas = append(got.deltas, event.Text)
			got.answer += event.Text
			return
		}
		got.terminal = event
	}))
	mu.Lock()
	defer mu.Unlock()
	t.Logf("btw answer to %q: %q (terminal %+v)", text, got.answer, got.terminal)
	return got
}

func runClaude(ctx context.Context, t *testing.T, path, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "claude %v: %s", args, out)
	return string(out)
}
