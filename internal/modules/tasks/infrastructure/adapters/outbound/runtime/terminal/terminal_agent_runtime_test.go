package terminal

import (
	"context"
	"errors"
	"iworkflow/internal/core/env"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const testProgram = "/bin/pi"

// spawnCall is one Spawn the runtime asked the terminal port for.
type spawnCall struct {
	taskID models.TaskID
	argv   []string
	env    []outbound.InteractiveEnvVar
	cwd    string
	limits models.ResourceLimits
}

// fakeTerminal is an InteractiveTerminal that records what it is asked and lets the test end a program.
type fakeTerminal struct {
	mu       sync.Mutex
	spawns   []spawnCall
	closed   []models.TaskID
	sessions map[models.TaskID]string
	spawnErr error
	closeErr error
	handler  func(models.TaskID, *int32)
	// onSpawn runs after a spawn is registered, with no lock held: it lets a test end the program as Spawn returns.
	onSpawn func()
}

func newFakeTerminal() *fakeTerminal {
	return &fakeTerminal{sessions: make(map[models.TaskID]string)}
}

func (f *fakeTerminal) Spawn(_ context.Context, taskID models.TaskID, argv []string, env []outbound.InteractiveEnvVar, cwd string, limits models.ResourceLimits) (string, error) {
	callback := f.onSpawn
	defer func() {
		if callback != nil {
			callback()
		}
	}()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.spawnErr != nil {
		return "", f.spawnErr
	}
	f.spawns = append(f.spawns, spawnCall{taskID: taskID, argv: slices.Clone(argv), env: slices.Clone(env), cwd: cwd, limits: limits})
	f.sessions[taskID] = "session-" + taskID.String()
	return f.sessions[taskID], nil
}

func (f *fakeTerminal) Close(_ context.Context, taskID models.TaskID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closeErr != nil {
		return f.closeErr
	}
	f.closed = append(f.closed, taskID)
	return nil
}

func (f *fakeTerminal) SessionOf(taskID models.TaskID) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.sessions[taskID]
	return id, ok
}

func (f *fakeTerminal) SetExitHandler(handler func(models.TaskID, *int32)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handler = handler
}

// exit simulates the program of a task ending, as the terminal port reports it.
func (f *fakeTerminal) exit(taskID models.TaskID, code *int32) {
	f.mu.Lock()
	handler := f.handler
	f.mu.Unlock()
	handler(taskID, code)
}

func (f *fakeTerminal) spawned() []spawnCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.spawns)
}

// recordingSink keeps the events of a task in arrival order.
type recordingSink struct {
	mu     sync.Mutex
	events []models.AgentEvent
}

func (s *recordingSink) Handle(_ context.Context, _ models.TaskID, event models.AgentEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
}

func (s *recordingSink) exits() []models.ProcessExited {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []models.ProcessExited
	for _, event := range s.events {
		if exited, ok := event.(models.ProcessExited); ok {
			out = append(out, exited)
		}
	}
	return out
}

func newTask(t *testing.T) models.TaskID {
	t.Helper()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	return id
}

func int32Ptr(v int32) *int32 { return &v }

func strPtr(v string) *string { return &v }

func TestFreshStartSpawnsOnTheFirstPromptWithItAsTheMessage(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	sink := &recordingSink{}
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, sink))
	assert.Empty(t, term.spawned(), "a fresh launch must not spawn before its first prompt")
	assert.True(t, runtime.IsRunning(context.Background(), id), "a pending launch reports running")

	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))
	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testProgram, "--", "hola"}, spawns[0].argv)
	assert.NotContains(t, spawns[0].argv, "--mode", "the TUI must not run in RPC mode")
	assert.Equal(t, "/wt", spawns[0].cwd)
	assert.Contains(t, spawns[0].env, outbound.InteractiveEnvVar{Key: "GENTLE_SHELL_INTERACTIVE_HOST", Value: "1"})
}

func TestResumeSpawnsAtOnceWithContinue(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testProgram, "--continue"}, spawns[0].argv)
	assert.NotContains(t, spawns[0].argv, "--mode")
}

func TestModelAndThinkingBecomeFlagsOfTheTUILaunch(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	options := models.LaunchOptions{
		Model:    &models.LaunchModel{Provider: "anthropic", Model: "sonnet"},
		Thinking: strPtr("high"),
	}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, options, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "x"}))
	assert.Equal(t,
		[]string{testProgram, "--provider", "anthropic", "--model", "sonnet", "--thinking", "high", "--", "x"},
		term.spawned()[0].argv)
}

func TestAPromptStartingWithDashIsNotReadAsAFlag(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "--help me"}))
	assert.Equal(t, []string{testProgram, "--", "--help me"}, term.spawned()[0].argv)
}

func TestAPromptStartingWithAtIsDeliveredAsAMessageWithALeadingSpace(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "@secret.md resume"}))
	assert.Equal(t, []string{testProgram, "--", " @secret.md resume"}, term.spawned()[0].argv,
		"without the space pi reads the whole prompt as a file name")
}

func TestImagesOfTheFirstPromptAreWrittenAsFilesAndNamedInThePrompt(t *testing.T) {
	term := newFakeTerminal()
	dir := t.TempDir()
	runtime := newTestRuntime(term).WithSideChannel(dir)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{
		Message: "mira",
		Images: []models.ImageAttachment{
			{Name: "../evil.png", MimeType: "image/png", Data: "AQID"},
			{Name: "b.jpg", MimeType: "image/jpeg", Data: "BAUG"},
		},
	}))

	first := filepath.Join(dir, id.String()+"-images", "image-1.png")
	second := filepath.Join(dir, id.String()+"-images", "image-2.jpg")
	content, err := os.ReadFile(first)
	require.NoError(t, err)
	assert.Equal(t, []byte{1, 2, 3}, content)
	content, err = os.ReadFile(second)
	require.NoError(t, err)
	assert.Equal(t, []byte{4, 5, 6}, content)

	argv := term.spawned()[0].argv
	require.Equal(t, endOfOptions, argv[len(argv)-2])
	prompt := argv[len(argv)-1]
	assert.True(t, strings.HasPrefix(prompt, "mira\n"), "the user's text comes first: %q", prompt)
	assert.Contains(t, prompt, first)
	assert.Contains(t, prompt, second)
}

func TestImagesWithoutAPrivateFolderAreRefused(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	err := runtime.Send(context.Background(), id, models.PromptCommand{
		Message: "mira",
		Images:  []models.ImageAttachment{{Name: "a.png", MimeType: "image/png", Data: "AQ=="}},
	})
	require.ErrorIs(t, err, werrors.Unsupported(errImagesInTUI))
	assert.Empty(t, term.spawned())
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "sin imagen"}), "the task stays pending")
}

func TestImagesAreRemovedWhenTheProgramEnds(t *testing.T) {
	term := newFakeTerminal()
	dir := t.TempDir()
	runtime := newTestRuntime(term).WithSideChannel(dir)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{
		Message: "mira",
		Images:  []models.ImageAttachment{{Name: "a.png", MimeType: "image/png", Data: "AQ=="}},
	}))
	require.NoError(t, runtime.Stop(context.Background(), id))
	assert.NoDirExists(t, filepath.Join(dir, id.String()+"-images"))
}

func TestCommandsAfterTheFirstPromptAreUnsupported(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()

	require.NoError(t, runtime.Start(ctx, id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.ErrorIs(t, runtime.Send(ctx, id, models.SteerCommand{Message: "s"}), werrors.Unsupported(errCommandNotInTUI), "a steer while pending")
	require.NoError(t, runtime.Send(ctx, id, models.PromptCommand{Message: "one"}))

	require.ErrorIs(t, runtime.Send(ctx, id, models.PromptCommand{Message: "two"}), werrors.Unsupported(errCommandNotInTUI), "a second prompt")
	require.ErrorIs(t, runtime.Send(ctx, id, models.SteerCommand{Message: "s"}), werrors.Unsupported(errCommandNotInTUI))
	require.ErrorIs(t, runtime.Send(ctx, id, models.FollowUpCommand{Message: "f"}), werrors.Unsupported(errCommandNotInTUI))
	require.ErrorIs(t, runtime.Send(ctx, id, models.AbortCommand{}), werrors.Unsupported(errCommandNotInTUI))
	require.ErrorIs(t, runtime.Send(ctx, id, models.SetModeCommand{}), werrors.Unsupported(errCommandNotInTUI))
	require.ErrorIs(t, runtime.Send(ctx, id, models.AnswerDialogCommand{DialogID: "d"}), werrors.Unsupported(errCommandNotInTUI))
	assert.Len(t, term.spawned(), 1, "only the first prompt spawns the program")
}

func TestSendToAnUnknownTaskIsAgentNotRunning(t *testing.T) {
	runtime := NewTerminalAgentRuntime(newFakeTerminal(), testProgram, "")
	require.ErrorIs(t, runtime.Send(context.Background(), newTask(t), models.PromptCommand{Message: "x"}), werrors.AgentNotRunning())
}

func TestStartRejectsATaskWhoseLaunchIsStillRunning(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()

	require.NoError(t, runtime.Start(ctx, id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.ErrorIs(t, runtime.Start(ctx, id, "/wt", true, models.LaunchOptions{}, &recordingSink{}), werrors.Runtime(errAlreadyRunning))
}

func TestStopClosesTheSessionAndDeliversOneExit(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()
	sink := &recordingSink{}

	require.NoError(t, runtime.Start(ctx, id, "/wt", false, models.LaunchOptions{}, sink))
	require.NoError(t, runtime.Send(ctx, id, models.PromptCommand{Message: "x"}))
	require.NoError(t, runtime.Stop(ctx, id))

	assert.Equal(t, []models.TaskID{id}, term.closed)
	assert.Equal(t, []models.ProcessExited{{Code: nil}}, sink.exits())
	assert.False(t, runtime.IsRunning(ctx, id))

	// A program that also reports its end later must not deliver a second exit.
	term.exit(id, int32Ptr(0))
	assert.Len(t, sink.exits(), 1)
}

func TestStopOfAPendingLaunchEndsWithoutAnEvent(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()
	sink := &recordingSink{}

	require.NoError(t, runtime.Start(ctx, id, "/wt", false, models.LaunchOptions{}, sink))
	require.NoError(t, runtime.Stop(ctx, id))
	assert.Equal(t, []models.TaskID{id}, term.closed, "the port may still keep the ended session of an earlier launch")
	assert.Empty(t, sink.exits())
	assert.False(t, runtime.IsRunning(ctx, id))
}

func TestTheProgramEndingDeliversProcessExitedWithItsCode(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()
	sink := &recordingSink{}

	require.NoError(t, runtime.Start(ctx, id, "/wt", true, models.LaunchOptions{}, sink))
	term.exit(id, int32Ptr(3))
	assert.Equal(t, []models.ProcessExited{{Code: int32Ptr(3)}}, sink.exits())
	assert.False(t, runtime.IsRunning(ctx, id))

	require.NoError(t, runtime.Stop(ctx, id))
	assert.Len(t, sink.exits(), 1, "stopping an ended agent delivers nothing more")
	assert.Equal(t, []models.TaskID{id}, term.closed, "stopping an ended agent releases its ended session")
}

func TestASpawnFailureLeavesNoLaunchBehind(t *testing.T) {
	term := newFakeTerminal()
	term.spawnErr = errors.New("no pty")
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()

	require.Error(t, runtime.Start(ctx, id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	assert.False(t, runtime.IsRunning(ctx, id))
}

func TestAFailedFirstSpawnKeepsTheLaunchPending(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()

	require.NoError(t, runtime.Start(ctx, id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	term.spawnErr = errors.New("no pty")
	require.Error(t, runtime.Send(ctx, id, models.PromptCommand{Message: "x"}))
	assert.True(t, runtime.IsRunning(ctx, id), "the caller stops the launch; the record is still there to stop")
}

func TestCapabilitiesDeclareNoCommandButResume(t *testing.T) {
	runtime := NewTerminalAgentRuntime(newFakeTerminal(), testProgram, "")
	caps := runtime.Capabilities(newTask(t))
	assert.Equal(t, models.AgentCapabilities{Resume: true}, caps)
}

func TestSessionOfReturnsTheSessionOfTheTerminalPort(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	ctx := context.Background()

	_, ok := runtime.SessionOf(id)
	assert.False(t, ok)
	require.NoError(t, runtime.Start(ctx, id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	session, ok := runtime.SessionOf(id)
	assert.True(t, ok)
	assert.Equal(t, "session-"+id.String(), session)
}

// newTestRuntime builds the runtime over the fake port and sets up the exit dispatch, as the composition root does.
func newTestRuntime(term *fakeTerminal) *TerminalAgentRuntime {
	runtime := NewTerminalAgentRuntime(term, testProgram, "")
	DispatchExits(term, runtime)
	return runtime
}

func TestExitsReachOnlyTheRuntimeThatOwnsTheTask(t *testing.T) {
	term := newFakeTerminal()
	pi := NewTerminalAgentRuntime(term, testProgram, "")
	gentleShell := NewTerminalAgentRuntime(term, "/bin/gentle-shell", "")
	DispatchExits(term, pi, gentleShell)
	ctx := context.Background()
	piSink := &recordingSink{}
	shellSink := &recordingSink{}
	piTask, shellTask := newTask(t), newTask(t)

	require.NoError(t, pi.Start(ctx, piTask, "/wt1", true, models.LaunchOptions{}, piSink))
	require.NoError(t, gentleShell.Start(ctx, shellTask, "/wt2", true, models.LaunchOptions{}, shellSink))
	term.exit(shellTask, int32Ptr(7))

	assert.Empty(t, piSink.exits())
	assert.Equal(t, []models.ProcessExited{{Code: int32Ptr(7)}}, shellSink.exits())
}

func uint32Ptr(v uint32) *uint32 { return &v }

func TestResumeLaunchPassesTheResourceLimitsToTheTerminal(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	options := models.LaunchOptions{Limits: models.ResourceLimits{MemoryMB: uint32Ptr(512), CPUPercent: uint32Ptr(150)}}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, options, &recordingSink{}))

	require.Len(t, term.spawns, 1)
	assert.Equal(t, options.Limits, term.spawns[0].limits)
}

func TestTheGeneralSwitchTurnsTheResourceLimitsOff(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	options := models.LaunchOptions{LimitsDisabled: true, Limits: models.ResourceLimits{MemoryMB: uint32Ptr(512)}}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, options, &recordingSink{}))

	require.Len(t, term.spawns, 1)
	assert.True(t, term.spawns[0].limits.IsUnlimited())
}

// A prompt whose quoted form exceeds the 128 KiB argument limit is refused with a clear error and leaves the task
// pending; one just under the limit is delivered intact, even when every character needs escaping.
func TestAPromptTooLongForTheLaunchIsRefusedAndTheTaskStaysPending(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	id := newTask(t)
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	err := runtime.Send(context.Background(), id, models.PromptCommand{Message: strings.Repeat("a", 130_000)})
	require.ErrorIs(t, err, werrors.Unsupported(errPromptTooLong), "over the 128 KiB argument limit")
	assert.Empty(t, term.spawned())

	long := strings.Repeat("línea con 'comillas'\n", 4_000)
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: long}), "the task stays pending")
	argv := term.spawned()[0].argv
	assert.Equal(t, long, argv[len(argv)-1], "an 80 KB prompt reaches the program unchanged")
}

// Windows limits the whole command line to 32,767 UTF-16 units, far below the POSIX argument limit: the same prompt
// can fit one shell and not the other, and a character outside the BMP counts twice.
func TestPromptFitsTheLaunchLimitOfEachShell(t *testing.T) {
	medium := strings.Repeat("a", 50_000)
	assert.True(t, promptFitsTheLaunch(env.Posix, medium))
	assert.False(t, promptFitsTheLaunch(env.PowerShell, medium))
	assert.True(t, promptFitsTheLaunch(env.PowerShell, strings.Repeat("a", 29_000)))
	assert.False(t, promptFitsTheLaunch(env.PowerShell, strings.Repeat("🙂", 15_000)), "each emoji is two UTF-16 units")
	assert.False(t, promptFitsTheLaunch(env.Posix, strings.Repeat("a", 130_000)))
}
