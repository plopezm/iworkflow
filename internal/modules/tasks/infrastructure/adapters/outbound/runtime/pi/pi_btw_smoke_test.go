//go:build unix

package pi_test

import (
	"context"
	"crypto/sha256"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/pi"
)

const (
	piSmokeEnv      = "IWF_BTW_SMOKE_PI"
	piSmokeTimeout  = 3 * time.Minute
	piSmokeModel    = "claude-haiku-5-5"
	piSmokeProvider = "claude-bridge"
	piSmokeBaseline = "Recuerda la palabra secreta: MANZANA. Responde solo OK."
	piSmokeQuestion = "¿Cuál es la palabra secreta? Responde solo la palabra."
)

// TestBtwSmokeAgainstTheRealPi is an opt-in smoke test: it spends a few tokens on the installed pi CLI. Run it with
// IWF_BTW_SMOKE_PI=1 (optionally IWF_PI_BIN, IWF_BTW_SMOKE_PI_PROVIDER). The provider defaults to claude-bridge, a
// package provider, so the fork loads its extension from the agent directory (PI_CODING_AGENT_DIR, default ~/.pi/agent,
// read only). The main session lives in a temporary session folder, so no session of the user is written. It proves,
// end to end, that a btw fork of pi sees the session, streams its answer, and leaves the main session file unchanged.
func TestBtwSmokeAgainstTheRealPi(t *testing.T) {
	if os.Getenv(piSmokeEnv) == "" {
		t.Skipf("set %s=1 to run the smoke test against the real pi CLI", piSmokeEnv)
	}
	program := os.Getenv("IWF_PI_BIN")
	if program == "" {
		program = "pi"
	}
	path, err := exec.LookPath(program)
	require.NoError(t, err, "pi binary not found")
	provider := piSmokeProvider
	if value := os.Getenv("IWF_BTW_SMOKE_PI_PROVIDER"); value != "" {
		provider = value
	}
	agentDir := os.Getenv("PI_CODING_AGENT_DIR")
	if agentDir == "" {
		home, homeErr := os.UserHomeDir()
		require.NoError(t, homeErr)
		agentDir = filepath.Join(home, ".pi", "agent")
	}
	var extensions []string
	if provider == "claude-bridge" {
		extensions = []string{filepath.Join(agentDir, "npm", "node_modules", "pi-claude-bridge")}
	}

	sessionDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), piSmokeTimeout)
	defer cancel()

	// The main session: a run with the same extensions as its fork, into the temporary session folder.
	mainArgs := []string{"-ne", "-ns"}
	for _, extension := range extensions {
		mainArgs = append(mainArgs, "-e", extension)
	}
	mainArgs = append(mainArgs, "--session-dir", sessionDir, "--provider", provider, "--model", piSmokeModel,
		"--tools", "read", "-p", piSmokeBaseline)
	out, err := exec.CommandContext(ctx, path, mainArgs...).CombinedOutput()
	require.NoError(t, err, "the main session failed: %s", out)
	require.NotEmpty(t, strings.TrimSpace(string(out)), "the main session produced no answer")

	session := findSessionFile(t, sessionDir)
	before := digest(t, session)

	adapter := pi.NewBtwRuntimeAdapter(path, pi.BtwConfig{AgentDir: agentDir})
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion(piSmokeQuestion)
	require.NoError(t, err)

	var events []models.BtwEvent
	err = adapter.Ask(ctx, taskID, t.TempDir(), session, question, func(event models.BtwEvent) {
		events = append(events, event)
	})

	require.NoError(t, err)
	require.NotEmpty(t, events)
	last := events[len(events)-1]
	require.Equal(t, models.BtwDone, last.Kind, "the answer must end done: %+v", events)
	var answer strings.Builder
	for _, event := range events {
		if event.Kind == models.BtwDelta {
			answer.WriteString(event.Text)
		}
	}
	assert.Contains(t, strings.ToUpper(answer.String()), "MANZANA", "the fork sees the session: %q", answer.String())
	assert.Positive(t, last.Tokens, "the usage of the fork is reported")
	assert.Equal(t, before, digest(t, session), "the main session file is never written by a fork")
}

// findSessionFile returns the one session file written under dir.
func findSessionFile(t *testing.T, dir string) string {
	t.Helper()
	var found []string
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".jsonl") {
			found = append(found, path)
		}
		return nil
	}))
	require.Len(t, found, 1, "the main session must write exactly one session file")
	return found[0]
}

func digest(t *testing.T, path string) [32]byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return sha256.Sum256(raw)
}
