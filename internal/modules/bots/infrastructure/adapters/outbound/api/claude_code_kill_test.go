//go:build unix

package api_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// shellClaude writes a POSIX script named claude into its own folder: body runs for every call, with the prompt on
// stdin. It skips where setsid, which detaches a child from the process group, is missing.
func shellClaude(t *testing.T, body string) string {
	t.Helper()
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid detaches the escaping child in these tests")
	}
	path := filepath.Join(t.TempDir(), "claude")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755))
	return path
}

// escapingChild is a shell snippet that starts a child with setsid: the child leaves the CLI's process group and,
// because it inherits stdout, keeps the output pipe open. The child writes its pid to pidFile first.
func escapingChild(pidFile string) string {
	return fmt.Sprintf("setsid sh -c 'echo $$ > %s; exec sleep 20' &", pidFile)
}

// readPID waits until pidFile holds a pid and returns it.
func readPID(t *testing.T, pidFile string) int {
	t.Helper()
	var raw string
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(pidFile)
		raw = strings.TrimSpace(string(data))
		return err == nil && raw != ""
	}, 5*time.Second, 10*time.Millisecond, "the child never wrote its pid")
	pid, err := strconv.Atoi(raw)
	require.NoError(t, err)
	return pid
}

// processGone reports whether pid no longer runs: it does not exist, or it is a killed zombie waiting to be reaped.
func processGone(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil {
		return true
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	closing := strings.LastIndexByte(string(raw), ')')
	fields := strings.Fields(string(raw)[closing+1:])
	return len(fields) > 0 && fields[0] == "Z"
}

// requireGone waits until pid is gone, polling so a slow kill does not flake the test.
func requireGone(t *testing.T, pid int) {
	t.Helper()
	require.Eventually(t, func() bool { return processGone(pid) }, 5*time.Second, 20*time.Millisecond,
		"process %d survived the call", pid)
}

// chatOnce asks the model once and returns the error.
func chatOnce(ctx context.Context, model interface {
	Complete(context.Context, models.ChatRequest) (models.ChatResponse, error)
}) error {
	_, err := model.Complete(ctx, models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})
	return err
}

// A child that left the CLI's process group with setsid is killed when the call times out.
func TestClaudeTimeoutKillsASetsidChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	bin := shellClaude(t, escapingChild(pidFile)+"\nsleep 30")
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: bin, Timeout: 400 * time.Millisecond}, "sonnet")

	start := time.Now()
	err := chatOnce(context.Background(), model)

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.Contains(t, err.Error(), "did not answer")
	assert.Less(t, time.Since(start), 5*time.Second)
	requireGone(t, readPID(t, pidFile))
}

// The same holds when the caller cancels the call.
func TestClaudeCancelKillsASetsidChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	bin := shellClaude(t, escapingChild(pidFile)+"\nsleep 30")
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: bin}, "sonnet")
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := chatOnce(ctx, model)

	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
	requireGone(t, readPID(t, pidFile))
}

// A CLI that prints its answer and exits succeeds at once even though a setsid child still holds stdout. The child is
// killed afterwards.
func TestClaudeAnswerSucceedsQuicklyWhenTheCLILeavesASetsidChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	bin := shellClaude(t, escapingChild(pidFile)+
		"\nwhile [ ! -s "+pidFile+" ]; do :; done\nprintf '%s' '"+envelope(t, "ok", false)+"'")
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: bin, Timeout: 10 * time.Second}, "sonnet")

	start := time.Now()
	resp, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})
	elapsed := time.Since(start)

	require.NoError(t, err)
	assert.Equal(t, "ok", resp.Text)
	assert.Less(t, elapsed, 2*time.Second, "the call waited for the output pipe instead of finishing with the CLI")
	requireGone(t, readPID(t, pidFile))
}

// A double-forked daemon that inherits stdout is orphaned before the timeout, so the tree no longer reaches it. It is
// still killed, because it holds the output pipe.
func TestClaudeTimeoutKillsADoubleForkedDaemon(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "daemon.pid")
	bin := shellClaude(t, "("+escapingChild(pidFile)+")\nsleep 30")
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: bin, Timeout: 400 * time.Millisecond}, "sonnet")

	err := chatOnce(context.Background(), model)

	require.Error(t, err)
	requireGone(t, readPID(t, pidFile))
}

// requireGoroutinesSettled waits until the goroutine count is back to before. It polls by hand: require.Eventually runs
// its condition in a goroutine of its own, which would count itself.
func requireGoroutinesSettled(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	require.LessOrEqual(t, runtime.NumGoroutine(), before, "goroutines started by the run are still alive")
}

// Calls return the goroutines they start: after several calls, with and without escaping children, the count settles
// back to where it was.
func TestClaudeCallsLeaveNoGoroutinesBehind(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	bin := shellClaude(t, "rm -f "+pidFile+"\n"+escapingChild(pidFile)+
		"\nwhile [ ! -s "+pidFile+" ]; do :; done\nprintf '%s' '"+envelope(t, "ok", false)+"'")
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: bin, Timeout: 10 * time.Second}, "sonnet")
	require.NoError(t, chatOnce(context.Background(), model))
	before := runtime.NumGoroutine()

	for range 3 {
		require.NoError(t, chatOnce(context.Background(), model))
	}
	requireGoroutinesSettled(t, before)
}

// A child that closed its output and lives on after the CLI exits is re-parented, so only the samples taken while the
// CLI lived can find it. The CLI lives long enough for the sampler to see the child.
func TestClaudeKillsASetsidChildThatClosedItsOutputAfterTheCLIExits(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	child := fmt.Sprintf("setsid sh -c 'echo $$ > %s; exec sleep 20' >/dev/null 2>&1 &", pidFile)
	bin := shellClaude(t, child+"\nsleep 0.5\nprintf '%s' '"+envelope(t, "ok", false)+"'")
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: bin, Timeout: 10 * time.Second}, "sonnet")

	start := time.Now()
	resp, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	require.NoError(t, err)
	assert.Equal(t, "ok", resp.Text)
	assert.Less(t, time.Since(start), 5*time.Second)
	requireGone(t, readPID(t, pidFile))
}
