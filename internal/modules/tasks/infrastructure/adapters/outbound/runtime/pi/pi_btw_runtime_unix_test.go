//go:build unix

package pi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/env"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// These tests run a shell script in place of pi, through the same login-shell launch the adapter uses, so the arguments,
// the stdin and the working directory are observed as the real launch delivers them.

const btwTestWait = 10 * time.Second

// sessionWithModel is a session file whose model is the built-in anthropic provider: no extension is loaded for it.
const sessionWithModel = `{"type":"session","version":3,"id":"s1","cwd":"/w"}` + "\n" +
	`{"type":"model_change","id":"m1","provider":"anthropic","modelId":"claude-haiku-5-5"}` + "\n"

// writeFakePi writes an executable script that stands in for the pi binary, in a folder of its own.
func writeFakePi(t *testing.T, body string) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), "pi")
	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\n"+body+"\n"), 0o755))
	return program
}

// newForkTestAdapter returns the adapter for program with a fixed environment: SHELL=/bin/sh, a private HOME and the PATH
// of the test, so the login shell is the same on every machine.
func newForkTestAdapter(t *testing.T, program string) *BtwRuntimeAdapter {
	t.Helper()
	adapter := NewBtwRuntimeAdapter(program, BtwConfig{AgentDir: t.TempDir()})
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

// sessionFileOf writes a session file in a folder of its own and returns its path.
func sessionFileOf(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "session.jsonl")
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	return file
}

// askCollect runs one Ask to its end and returns its events in arrival order and the error of Ask.
func askCollect(t *testing.T, adapter *BtwRuntimeAdapter, cwd, sessionFile, prompt string) ([]models.BtwEvent, error) {
	t.Helper()
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion(prompt)
	require.NoError(t, err)
	var events []models.BtwEvent
	err = adapter.Ask(context.Background(), taskID, cwd, sessionFile, question, func(event models.BtwEvent) {
		events = append(events, event)
	})
	return events, err
}

// The fake pi records its arguments and stdin next to itself, then answers like the JSON stream of pi does.
const answeringPi = `dir=$(dirname "$0")
cat > "$dir/stdin"
printf '%s\n' "$@" > "$dir/args"
printf '%s\n' '{"type":"session","version":3,"id":"fork","cwd":"/w"}'
printf '%s\n' '{"type":"agent_start"}'
printf '%s\n' '{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Hola "}}'
printf '%s\n' '{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"mundo"}}'
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","usage":{"input":120,"output":7}}}'
printf '%s\n' '{"type":"agent_settled","aborted":false}'`

func TestBtwForkAnswersFromTheSessionFileAndCleansUp(t *testing.T) {
	program := writeFakePi(t, answeringPi)
	adapter := newForkTestAdapter(t, program)
	session := sessionFileOf(t, sessionWithModel)
	before, err := os.ReadFile(session)
	require.NoError(t, err)
	worktree := t.TempDir()

	events, err := askCollect(t, adapter, worktree, session, "¿qué cambió?")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola "), models.NewBtwDelta("mundo"), models.NewBtwDone(127),
	}, events)

	dir := filepath.Dir(program)
	stdin, err := os.ReadFile(filepath.Join(dir, "stdin"))
	require.NoError(t, err)
	assert.Equal(t, "¿qué cambió?", string(stdin), "the question is the whole of stdin")
	args := readLines(t, filepath.Join(dir, "args"))
	assert.Equal(t, []string{"-ne", "-ns", "--fork", session}, args[:4], "the fork is the session file, with no extension")
	assert.Equal(t, "read,grep,find,ls", args[indexOfLine(t, args, "--tools")+1])
	assert.Equal(t, "json", args[indexOfLine(t, args, "--mode")+1])
	assert.Equal(t, "-p", args[len(args)-1])

	sessionDir := args[indexOfLine(t, args, "--session-dir")+1]
	assert.NotEqual(t, filepath.Dir(session), sessionDir, "the fork writes to a folder of its own")
	_, statErr := os.Stat(sessionDir)
	assert.True(t, os.IsNotExist(statErr), "the temporary session folder is removed after the answer")

	after, err := os.ReadFile(session)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the source session file is never written")
}

// pi writes its session file only after the first message, so a session reported before that has no file yet. The question
// is refused for now and the session is kept: it is not ErrBtwSessionGone, which would make the use case forget it, and pi
// does not run.
func TestBtwForkBeforeThePiSessionFileExistsIsRefusedAndRunsNothing(t *testing.T) {
	program := writeFakePi(t, `touch "$(dirname "$0")/ran"`+"\n"+answeringPi)
	adapter := newForkTestAdapter(t, program)
	missing := filepath.Join(t.TempDir(), "not-yet.jsonl")

	events, err := askCollect(t, adapter, t.TempDir(), missing, "¿qué?")

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.NotErrorIs(t, err, werrors.ErrBtwSessionGone, "the session must not be forgotten")
	assert.Empty(t, events)
	_, ranErr := os.Stat(filepath.Join(filepath.Dir(program), "ran"))
	assert.True(t, os.IsNotExist(ranErr), "pi must not run for a session file that is not there yet")
}

// Once pi has written the session file, the same session answers the question.
func TestBtwForkAnswersOnceThePiSessionFileExists(t *testing.T) {
	adapter := newForkTestAdapter(t, writeFakePi(t, answeringPi))
	session := filepath.Join(t.TempDir(), "session.jsonl")

	_, err := askCollect(t, adapter, t.TempDir(), session, "¿qué?")
	require.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	require.NoError(t, os.WriteFile(session, []byte(sessionWithModel), 0o600))

	events, err := askCollect(t, adapter, t.TempDir(), session, "¿qué?")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{
		models.NewBtwDelta("Hola "), models.NewBtwDelta("mundo"), models.NewBtwDone(127),
	}, events)
}

// A task with no session file to fork cannot be answered here: pi cannot list the sessions of a folder.
func TestBtwForkWithoutASessionFileIsNotRunnable(t *testing.T) {
	adapter := newForkTestAdapter(t, writeFakePi(t, answeringPi))

	events, err := askCollect(t, adapter, t.TempDir(), "", "¿qué?")

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Empty(t, events)
}

func TestBtwForkThatExitsWithAnErrorFailsWithItsExitCodeAndStderr(t *testing.T) {
	adapter := newForkTestAdapter(t, writeFakePi(t, `echo "boom" >&2`+"\n"+`exit 3`))

	events, err := askCollect(t, adapter, t.TempDir(), sessionFileOf(t, sessionWithModel), "¿qué?")

	require.NoError(t, err, "a fork that started always ends with a terminal event")
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("el fork terminó con error (código 3): boom")}, events)
}

func TestBtwForkCancelledMidAnswerEndsWithoutLeavingItsFolder(t *testing.T) {
	program := writeFakePi(t, `dir=$(dirname "$0")
cat > "$dir/stdin"
printf '%s\n' "$@" > "$dir/args"
printf '%s\n' '{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Empiezo"}}'
sleep 30`)
	adapter := newForkTestAdapter(t, program)
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion("¿y ahora?")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []models.BtwEvent
	started := time.Now()

	err = adapter.Ask(ctx, taskID, t.TempDir(), sessionFileOf(t, sessionWithModel), question, func(event models.BtwEvent) {
		events = append(events, event)
		if event.Kind == models.BtwDelta {
			cancel()
		}
	})

	require.NoError(t, err)
	assert.Less(t, time.Since(started), btwTestWait, "a cancelled fork is stopped, not waited for")
	require.NotEmpty(t, events)
	assert.Equal(t, models.NewBtwFailed("cancelled"), events[len(events)-1], "the cancellation is the terminal event")
	args := readLines(t, filepath.Join(filepath.Dir(program), "args"))
	sessionDir := args[indexOfLine(t, args, "--session-dir")+1]
	_, statErr := os.Stat(sessionDir)
	assert.True(t, os.IsNotExist(statErr), "the temporary session folder is removed on cancel too")
}

// pi retries a failed assistant message: when the retry succeeds the question is answered, not failed.
func TestBtwForkAnswersWhenPiRetriesAFailedMessage(t *testing.T) {
	adapter := newForkTestAdapter(t, writeFakePi(t, `printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"overloaded","usage":{"input":1,"output":0}}}'
printf '%s\n' '{"type":"message_update","usage":{"input":1,"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Hola"}}'
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","usage":{"input":2,"output":3}}}'
printf '%s\n' '{"type":"agent_settled","aborted":false}'`))

	events, err := askCollect(t, adapter, t.TempDir(), sessionFileOf(t, sessionWithModel), "¿qué?")

	require.NoError(t, err)
	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("Hola"), models.NewBtwDone(6)}, events)
}

// A line of the answer over the stream limit fails the question at once and never hangs: pi keeps writing after it, so the
// rest of its output is drained and the fork exits. The limit is 16 MiB, so the line is written by the fake pi as it is.
func TestBtwForkWithALineOverTheStreamLimitFailsWithoutHanging(t *testing.T) {
	adapter := newForkTestAdapter(t, writeFakePi(t, `head -c 17000000 /dev/zero | tr '\0' x
printf '\n'
head -c 300000 /dev/zero | tr '\0' y
printf '\n'`))
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	question, err := models.NewBtwQuestion("¿qué?")
	require.NoError(t, err)
	var events []models.BtwEvent
	done := make(chan error, 1)
	go func() {
		done <- adapter.Ask(context.Background(), taskID, t.TempDir(), sessionFileOf(t, sessionWithModel), question, func(event models.BtwEvent) {
			events = append(events, event)
		})
	}()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(btwTestWait):
		require.FailNow(t, "the question hangs on a line over the stream limit")
	}
	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("una línea de la respuesta del fork supera el límite")}, events)
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

func indexOfLine(t *testing.T, lines []string, value string) int {
	t.Helper()
	for i, line := range lines {
		if line == value {
			return i
		}
	}
	require.Failf(t, "missing line", "%s is not in %v", value, lines)
	return -1
}
