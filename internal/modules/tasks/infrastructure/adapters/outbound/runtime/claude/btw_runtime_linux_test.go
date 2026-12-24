//go:build linux

package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/env"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// These tests run a shell script in place of claude, through the same login-shell launch the adapter uses, so the
// arguments and the working directory are observed as the real launch delivers them. They read /proc, so they are
// Linux-only, like the process lifecycle tests of the runtime package.

const btwWait = 10 * time.Second

// writeFakeClaude writes an executable script that stands in for the claude binary.
func writeFakeClaude(t *testing.T, body string) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), "claude")
	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\n"+body+"\n"), 0o755))
	return program
}

// newForkAdapter returns the adapter for program with a fixed environment: SHELL=/bin/sh, a private HOME and the PATH
// of the test, so the login shell is the same on every machine.
func newForkAdapter(t *testing.T, program string) *StreamRuntimeAdapter {
	t.Helper()
	adapter := NewStreamRuntimeAdapter(program)
	home := t.TempDir()
	adapter.hostEnv = func() []env.Var {
		return []env.Var{
			{Key: "HOME", Value: home},
			{Key: "SHELL", Value: "/bin/sh"},
			{Key: "PATH", Value: os.Getenv("PATH")},
		}
	}
	return adapter
}

// askCollect runs one Ask to its end and returns its events in arrival order and the error of Ask.
func askCollect(t *testing.T, adapter *StreamRuntimeAdapter, cwd, prompt string) ([]models.BtwEvent, error) {
	t.Helper()
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion(prompt)
	require.NoError(t, err)
	var events []models.BtwEvent
	err = adapter.Ask(context.Background(), taskID, cwd, "", question, func(event models.BtwEvent) {
		events = append(events, event)
	})
	return events, err
}

func TestBtwAskStreamsTheForkAnswerInOrderWithOneTerminalEvent(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	adapter := newForkAdapter(t, writeFakeClaude(t, "cat '"+fixture+"'"))

	events, err := askCollect(t, adapter, t.TempDir(), "¿qué hay?")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola"),
		models.NewBtwDelta(" mundo"),
		models.NewBtwDone(120),
	}, events)
	requireOneTerminalLast(t, events)
}

func TestBtwAskPassesTheReadOnlyArgumentsAndRunsInTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args")
	cwdFile := filepath.Join(t.TempDir(), "cwd")
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"printf '%s\\n' \"$@\" > '"+argsFile+"'\npwd -P > '"+cwdFile+"'"))

	_, err := askCollect(t, adapter, dir, "¿qué hay?")

	require.NoError(t, err)
	gotArgs, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.Equal(t, btwArgs(""), strings.Split(strings.TrimSuffix(string(gotArgs), "\n"), "\n"))
	gotCwd, err := os.ReadFile(cwdFile)
	require.NoError(t, err)
	wantCwd, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	assert.Equal(t, wantCwd, strings.TrimSuffix(string(gotCwd), "\n"))
}

func TestBtwAskEndsWithAFailureNamingTheExitCodeAndStderr(t *testing.T) {
	adapter := newForkAdapter(t, writeFakeClaude(t, "echo boom >&2\nexit 3"))

	events, err := askCollect(t, adapter, t.TempDir(), "hola")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("el fork terminó con error (código 3): boom")}, events)
	requireOneTerminalLast(t, events)
}

func TestBtwAskFailsWhenTheForkExitsNonZeroEvenAfterADoneResult(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	adapter := newForkAdapter(t, writeFakeClaude(t, "cat '"+fixture+"'\nexit 2"))

	events, err := askCollect(t, adapter, t.TempDir(), "hola")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola"),
		models.NewBtwDelta(" mundo"),
		models.NewBtwFailed("el fork terminó con error (código 2)"),
	}, events)
	requireOneTerminalLast(t, events)
}

func TestBtwAskFailsWithoutAnAnswerWhenTheForkExitsCleanly(t *testing.T) {
	adapter := newForkAdapter(t, writeFakeClaude(t, "exit 0"))

	events, err := askCollect(t, adapter, t.TempDir(), "hola")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("el fork terminó sin respuesta")}, events)
}

func TestBtwAskReportsAProgramThatCannotBeStarted(t *testing.T) {
	adapter := newForkAdapter(t, filepath.Join(t.TempDir(), "no-such-claude"))

	events, err := askCollect(t, adapter, t.TempDir(), "hola")

	require.NoError(t, err)
	requireOneTerminalLast(t, events)
	require.Len(t, events, 1)
	assert.Equal(t, models.BtwFailed, events[0].Kind)
	assert.Contains(t, events[0].Text, "código 127")
}

func TestBtwAskWithoutAWorkingDirectoryIsNotRunnable(t *testing.T) {
	adapter := newForkAdapter(t, writeFakeClaude(t, "echo should-not-run"))

	events, err := askCollect(t, adapter, "", "hola")

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Empty(t, events)
}

func TestBtwAskCancelKillsTheForkAndEndsWithOneCancelledFailure(t *testing.T) {
	dir := t.TempDir()
	parentFile := filepath.Join(dir, "parent")
	childFile := filepath.Join(dir, "child")
	// The fork starts a grandchild in its group, as an MCP server would. Cancelling must stop both.
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"sleep 60 &\necho $! > '"+childFile+"'\necho $$ > '"+parentFile+"'\nwait"))
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion("hola")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []models.BtwEvent
	askDone := make(chan error, 1)
	go func() {
		askDone <- adapter.Ask(ctx, taskID, t.TempDir(), "", question, func(event models.BtwEvent) {
			events = append(events, event)
		})
	}()
	parent := waitForPID(t, parentFile)
	child := waitForPID(t, childFile)

	cancel()

	select {
	case err := <-askDone:
		require.NoError(t, err)
	case <-time.After(btwWait):
		t.Fatal("Ask did not return after its context was cancelled")
	}
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("cancelled")}, events)
	assert.Eventually(t, func() bool {
		return !processLive(parent) && !processLive(child)
	}, btwWait, 20*time.Millisecond, "the fork and its grandchild must not survive the cancel")
}

// TestBtwAskEndsWhenTheForkExitsWhileADescendantHoldsItsStdout covers a fork that prints its answer, exits, and
// leaves a background process holding the inherited stdout. The answer must end within the wait delay, not when that
// process closes the pipe, and the leftover process must be killed with the fork's group.
func TestBtwAskEndsWhenTheForkExitsWhileADescendantHoldsItsStdout(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	childFile := filepath.Join(t.TempDir(), "child")
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"sleep 60 &\necho $! > '"+childFile+"'\ncat '"+fixture+"'"))
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion("hola")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []models.BtwEvent
	askDone := make(chan error, 1)
	go func() {
		askDone <- adapter.Ask(ctx, taskID, t.TempDir(), "", question, func(event models.BtwEvent) {
			events = append(events, event)
		})
	}()
	child := waitForPID(t, childFile)

	select {
	case err := <-askDone:
		require.NoError(t, err)
	case <-time.After(btwWait):
		cancel()
		// The join only stops the goroutine before the test fails, so the error of the cancelled Ask is only logged.
		if err := <-askDone; err != nil {
			t.Logf("Ask after cancel: %v", err)
		}
		t.Fatal("the answer did not end while a descendant held the stdout of the exited fork")
	}
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola"),
		models.NewBtwDelta(" mundo"),
		models.NewBtwDone(120),
	}, events)
	requireOneTerminalLast(t, events)
	assert.Eventually(t, func() bool {
		return !processLive(child)
	}, btwWait, 20*time.Millisecond, "the descendant holding stdout must be killed with the fork's group")
}

// btwTestWaitDelay is the pipe bound the fallback tests inject, so they run in well under a second. A fork gets the same
// bound once it exited, whatever pipes its descendants hold.
const btwTestWaitDelay = 400 * time.Millisecond

// noExitProbe is the probe of a platform without one: the fork is always reaped first.
func noExitProbe(int) bool { return false }

// TestBtwAskWithoutAnExitProbeEndsOneWaitDelayAfterTheExitWhenADescendantHoldsStdoutAndStderr runs the path of a platform
// without the exit probe: the fork is reaped first. A background process that inherited both pipes of the fork holds them
// open after the exit. The answer must end one wait delay after the exit, not two (one for stderr, one for stdout). On
// that path the descendant is not killed, so the test kills it itself.
func TestBtwAskWithoutAnExitProbeEndsOneWaitDelayAfterTheExitWhenADescendantHoldsStdoutAndStderr(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	childFile := filepath.Join(t.TempDir(), "child")
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"sleep 60 &\necho $! > '"+childFile+"'\ncat '"+fixture+"'"))
	question, err := models.NewBtwQuestion("hola")
	require.NoError(t, err)

	var events []models.BtwEvent
	askDone := make(chan error, 1)
	started := time.Now()
	go func() {
		askDone <- adapter.ask(context.Background(), t.TempDir(), "", question, func(event models.BtwEvent) {
			events = append(events, event)
		}, forkWait{probe: noExitProbe, ownStderr: true, delay: btwTestWaitDelay})
	}()
	child := waitForPID(t, childFile)
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	select {
	case err := <-askDone:
		require.NoError(t, err)
	case <-time.After(btwWait):
		t.Fatal("the answer did not end while a descendant held the pipes of the exited fork")
	}
	elapsed := time.Since(started)
	// Two sequential waits would take at least twice the delay; stay just below that so a loaded host does not flake.
	assert.Less(t, elapsed, btwTestWaitDelay*2-20*time.Millisecond, "the pipes must share one wait delay after the exit, not wait one for each")
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola"),
		models.NewBtwDelta(" mundo"),
		models.NewBtwDone(120),
	}, events)
	requireOneTerminalLast(t, events)
}

// TestBtwAskWithoutAnExitProbeEndsWhenADescendantHoldsStdoutOnly runs the path of a platform without the exit probe with a
// background process that keeps only the stdout of the fork open: the answer ends after the wait delay, and the descendant
// is killed by the test.
func TestBtwAskWithoutAnExitProbeEndsWhenADescendantHoldsStdoutOnly(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	childFile := filepath.Join(t.TempDir(), "child")
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"sleep 60 2>/dev/null &\necho $! > '"+childFile+"'\ncat '"+fixture+"'"))
	question, err := models.NewBtwQuestion("hola")
	require.NoError(t, err)

	var events []models.BtwEvent
	askDone := make(chan error, 1)
	go func() {
		askDone <- adapter.ask(context.Background(), t.TempDir(), "", question, func(event models.BtwEvent) {
			events = append(events, event)
		}, forkWait{probe: noExitProbe, ownStderr: true, delay: btwTestWaitDelay})
	}()
	child := waitForPID(t, childFile)
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	select {
	case err := <-askDone:
		require.NoError(t, err)
	case <-time.After(btwWait):
		t.Fatal("the answer did not end while a descendant held the stdout of the exited fork")
	}
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola"),
		models.NewBtwDelta(" mundo"),
		models.NewBtwDone(120),
	}, events)
	requireOneTerminalLast(t, events)
}

// TestBtwAskSendsTheQuestionOnStdinAndNotInTheArguments checks that the question never reaches argv, where a process
// listing or a prompt that starts with a dash would show it. The fork reads it from stdin, which the adapter closes after
// the question, so the fake sees the whole question and nothing else.
func TestBtwAskSendsTheQuestionOnStdinAndNotInTheArguments(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	stdinFile := filepath.Join(t.TempDir(), "stdin")
	prompt := "--dangerously-skip-permissions ¿qué \"hay\" en $HOME?\nsegunda línea"
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"printf '%s\\n' \"$@\" > '"+argsFile+"'\ncat > '"+stdinFile+"'"))

	_, err := askCollect(t, adapter, t.TempDir(), prompt)

	require.NoError(t, err)
	gotArgs, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.NotContains(t, string(gotArgs), "hay", "the question must not be in argv")
	assert.NotContains(t, string(gotArgs), "dangerously", "the question must not be in argv")
	gotStdin, err := os.ReadFile(stdinFile)
	require.NoError(t, err)
	assert.Equal(t, prompt, string(gotStdin))
}

// TestBtwAskKeepsADoneAnswerWhenADescendantEscapesTheGroupAndHoldsStderr covers a fork that answers and exits cleanly while
// a descendant that left the fork's group (setsid) keeps the inherited stderr open. The group kill does not reach it, so
// exec reports ErrWaitDelay after the exit. That is not a failure: the answer the fork finished stays done.
func TestBtwAskKeepsADoneAnswerWhenADescendantEscapesTheGroupAndHoldsStderr(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	childFile := filepath.Join(t.TempDir(), "child")
	adapter := newForkAdapter(t, writeFakeClaude(t,
		"setsid sleep 60 >/dev/null &\necho $! > '"+childFile+"'\ncat '"+fixture+"'"))

	var events []models.BtwEvent
	askDone := make(chan error, 1)
	go func() {
		askDone <- adapter.ask(context.Background(), t.TempDir(), "", mustQuestion(t, "hola"), func(event models.BtwEvent) {
			events = append(events, event)
		}, platformForkWait())
	}()
	child := waitForPID(t, childFile)
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })

	select {
	case err := <-askDone:
		require.NoError(t, err)
	case <-time.After(btwWait):
		t.Fatal("the answer did not end while a descendant held the stderr of the exited fork")
	}
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola"),
		models.NewBtwDelta(" mundo"),
		models.NewBtwDone(120),
	}, events)
}

// mustQuestion returns the question of text, failing the test when it is not a valid question.
func mustQuestion(t *testing.T, text string) models.BtwQuestion {
	t.Helper()
	question, err := models.NewBtwQuestion(text)
	require.NoError(t, err)
	return question
}

// waitForPID polls a file the fake fork writes its pid into, and returns the pid once it parses.
func waitForPID(t *testing.T, file string) int {
	t.Helper()
	deadline := time.Now().Add(btwWait)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(file)
		if err == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil {
				return pid
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			require.NoError(t, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.Failf(t, "pid not written", "file %s", file)
	return 0
}

// processLive reports whether pid is a running process: a zombie has already died, so it does not count.
func processLive(pid int) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	closing := strings.LastIndexByte(string(raw), ')')
	if closing < 0 || closing+2 >= len(raw) {
		return false
	}
	state := string(raw[closing+2])
	return state != "Z" && state != "X"
}

// TestBtwAskClosesItsPipesWhenTheForkEnds checks that an answer leaves no pipe open, on both paths: the one with the exit
// probe and the one that reaps the fork first, which has a stderr pipe of its own. The first answer may open the
// descriptors the runtime keeps for later, so the count is taken after it.
func TestBtwAskClosesItsPipesWhenTheForkEnds(t *testing.T) {
	fixture, err := filepath.Abs(filepath.Join("testdata", "btw", "delta_and_result.jsonl"))
	require.NoError(t, err)
	adapter := newForkAdapter(t, writeFakeClaude(t, "cat '"+fixture+"'"))
	question, err := models.NewBtwQuestion("hola")
	require.NoError(t, err)
	cwd := t.TempDir()
	sink := func(models.BtwEvent) {}
	paths := map[string]forkWait{
		"with the exit probe": {probe: probeForkExit, delay: btwWaitDelay},
		"reaped first":        {probe: noExitProbe, ownStderr: true, delay: btwTestWaitDelay},
	}
	for name, wait := range paths {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, adapter.ask(context.Background(), cwd, "", question, sink, wait))
			before := openFiles(t)

			require.NoError(t, adapter.ask(context.Background(), cwd, "", question, sink, wait))

			assert.Equal(t, before, openFiles(t), "an answer must close the pipes it opened")
		})
	}
}

// openFiles counts the descriptors open in this process.
func openFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	require.NoError(t, err)
	return len(entries)
}
