package terminal

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	testClaude  = "/bin/claude"
	testHookExe = "/opt/iworkflow/iworkflow"
)

// newClaudeTestRuntime builds the Claude terminal runtime over the fake port and sets up the exit dispatch.
func newClaudeTestRuntime(term *fakeTerminal, hookExecutable string) *TerminalAgentRuntime {
	runtime := NewClaudeTerminalRuntime(term, testClaude, hookExecutable)
	DispatchExits(term, runtime)
	return runtime
}

func TestClaudeResumeSpawnsAtOnceWithContinue(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testClaude, "--continue"}, spawns[0].argv)
	assert.NotContains(t, spawns[0].argv, "-p", "the TUI runs, not the print mode")
	assert.NotContains(t, spawns[0].argv, "--output-format")
}

func TestClaudeFreshStartSpawnsOnTheFirstPromptAfterDashDash(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	assert.Empty(t, term.spawned(), "a fresh launch must not spawn before its first prompt")
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))

	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testClaude, "--", "hola"}, spawns[0].argv)
	assert.Equal(t, "/wt", spawns[0].cwd)
	assert.Empty(t, spawns[0].env, "claude reads its hooks from --settings, not from the environment")
}

func TestClaudeModelAndEffortBecomeFlagsWithoutAProviderFlag(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)
	options := models.LaunchOptions{
		Model:    &models.LaunchModel{Provider: "anthropic", Model: "sonnet"},
		Thinking: strPtr("high"),
	}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, options, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "x"}))
	assert.Equal(t,
		[]string{testClaude, "--model", "sonnet", "--effort", "high", "--", "x"},
		term.spawned()[0].argv)
}

func TestClaudeEffortMapsLikeTheChatAdapter(t *testing.T) {
	cases := []struct {
		name     string
		thinking *string
		want     []string
	}{
		{"no thinking level", nil, nil},
		{"off has no flag", strPtr("off"), nil},
		{"minimal becomes low", strPtr("minimal"), []string{"--effort", "low"}},
		{"high is passed as is", strPtr("high"), []string{"--effort", "high"}},
		{"xhigh is passed as is", strPtr("xhigh"), []string{"--effort", "xhigh"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := newFakeTerminal()
			runtime := newClaudeTestRuntime(term, "")
			id := newTask(t)
			require.NoError(t, runtime.Start(context.Background(), id, "/wt", false,
				models.LaunchOptions{Thinking: tc.thinking}, &recordingSink{}))
			require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "x"}))
			want := append([]string{testClaude}, tc.want...)
			want = append(want, "--", "x")
			assert.Equal(t, want, term.spawned()[0].argv)
		})
	}
}

func TestClaudeDeliversAFirstPromptThatIsASubcommandWithALeadingSpace(t *testing.T) {
	for _, message := range []string{"doctor", "auth", " Agents ", "help"} {
		t.Run(message, func(t *testing.T) {
			term := newFakeTerminal()
			runtime := newClaudeTestRuntime(term, "")
			id := newTask(t)
			require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

			require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: message}))
			assert.Equal(t, []string{testClaude, "--", " " + message}, term.spawned()[0].argv,
				"the space keeps claude from running the subcommand instead of its TUI")
		})
	}
}

func TestClaudeAPromptThatOnlyStartsWithASubcommandNameIsNotRefused(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "auth status is broken, fix it"}))
	assert.Equal(t, []string{testClaude, "--", "auth status is broken, fix it"}, term.spawned()[0].argv)
}

func TestClaudeAPromptStartingWithAtIsDelivered(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "@secret.md resume"}))
	assert.Equal(t, []string{testClaude, "--", " @secret.md resume"}, term.spawned()[0].argv)
}

func TestClaudeSettingsHookEveryLifecycleEventWithTheExecutable(t *testing.T) {
	const events = "/side/task/events.jsonl"
	body, err := claudeSettings(testHookExe, events)
	require.NoError(t, err)

	var parsed struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string   `json:"type"`
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal(body, &parsed))

	wantArgs := []string{"side-channel", "claude", "--events", events}
	expected := map[string]string{
		"UserPromptSubmit": "",
		"Stop":             "",
		"Notification":     "",
		"PostToolUse":      "",
		"PermissionDenied": "",
	}
	assert.Len(t, parsed.Hooks, len(expected), "only the events the translator maps are hooked, not SubagentStop")
	for event, matcher := range expected {
		groups, ok := parsed.Hooks[event]
		require.True(t, ok, "event %s is hooked", event)
		require.Len(t, groups, 1, event)
		assert.Equal(t, matcher, groups[0].Matcher, event)
		require.Len(t, groups[0].Hooks, 1, event)
		hook := groups[0].Hooks[0]
		assert.Equal(t, "command", hook.Type, event)
		assert.Equal(t, testHookExe, hook.Command, "exec form: the executable itself, no shell quoting")
		assert.Equal(t, wantArgs, hook.Args, event)
	}
}

func TestClaudeSpawnWritesThePrivateSettingsAndTheHooksReachTheSink(t *testing.T) {
	dir := t.TempDir()
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, testHookExe).WithSideChannel(dir)
	id := newTask(t)
	sink := &recordingSink{}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, sink))
	spawns := term.spawned()
	require.Len(t, spawns, 1)
	require.Len(t, spawns[0].argv, 4)
	assert.Equal(t, []string{testClaude, "--continue", "--settings"}, spawns[0].argv[:3])
	settingsPath := spawns[0].argv[3]

	folder := filepath.Join(dir, id.String())
	assert.Equal(t, filepath.Dir(settingsPath), folder)
	info, err := os.Stat(folder)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	info, err = os.Stat(settingsPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// The hook command the settings name is the one the runtime tails: running it delivers the run to the sink.
	body, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	events := hookEventsPath(t, body)
	require.NoError(t, sidechannel.RunHook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"x"}`), events))
	require.Eventually(t, func() bool { return len(sink.all()) == 1 }, 2*time.Second, 20*time.Millisecond)
	assert.Equal(t, models.RunStarted{}, sink.all()[0])

	term.exit(id, int32Ptr(0))
	assert.Equal(t, []models.AgentEvent{models.RunStarted{}, models.ProcessExited{Code: int32Ptr(0)}}, sink.all())
	assert.NoDirExists(t, folder, "the folder of the task is removed when its program ends")
}

func TestClaudeWithoutAHookExecutableLaunchesWithoutASettingsFile(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "").WithSideChannel(t.TempDir())
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	assert.Equal(t, []string{testClaude, "--continue"}, term.spawned()[0].argv)
}

func TestClaudeASideChannelThatCannotBePreparedDoesNotBlockTheLaunch(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, nil, 0o600))
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, testHookExe).WithSideChannel(filepath.Join(blocker, "side"))
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	assert.Equal(t, []string{testClaude, "--continue"}, term.spawned()[0].argv, "launched without the hooks")
	assert.True(t, runtime.IsRunning(context.Background(), id))
}

func TestClaudeCapabilitiesMatchThePiTerminal(t *testing.T) {
	runtime := newClaudeTestRuntime(newFakeTerminal(), testHookExe)
	assert.Equal(t, models.AgentCapabilities{Resume: true}, runtime.Capabilities(newTask(t)))
	assert.Equal(t,
		models.AgentCapabilities{ModelSelection: true, ThinkingLevels: true, Resume: true},
		runtime.RuntimeCapabilities(nil))
}

// hookEventsPath reads the events file the first hook of the settings appends to.
func hookEventsPath(t *testing.T, settings []byte) string {
	t.Helper()
	var parsed struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Args []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal(settings, &parsed))
	group := parsed.Hooks["UserPromptSubmit"]
	require.Len(t, group, 1)
	require.Len(t, group[0].Hooks, 1)
	args := group[0].Hooks[0].Args
	require.Len(t, args, 4)
	return args[3]
}

func TestClaudeGivesTheRelatedProjectFoldersAsInChat(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)
	options := models.LaunchOptions{AddDirs: []string{"/other/api", "/other/web"}}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, options, &recordingSink{}))

	assert.Equal(t, []string{
		testClaude, "--continue",
		"--add-dir", "/other/api", "--add-dir", "/other/web",
		"--disallowedTools=Edit(//other/api/**)", "--disallowedTools=Edit(//other/web/**)",
	}, term.spawned()[0].argv)
}

func TestClaudeRestartForRelatedProjectsGivesTheNewFoldersAndContinues(t *testing.T) {
	term := newFakeTerminal()
	runtime := newClaudeTestRuntime(term, "")
	id := newTask(t)
	ctx := context.Background()

	require.NoError(t, runtime.Start(ctx, id, "/wt", true, models.LaunchOptions{AddDirs: []string{"/other/api"}}, &recordingSink{}))
	require.NoError(t, runtime.Stop(ctx, id))
	require.NoError(t, runtime.Start(ctx, id, "/wt", true, models.LaunchOptions{AddDirs: []string{"/other/api", "/other/web"}}, &recordingSink{}))

	spawns := term.spawned()
	require.Len(t, spawns, 2)
	assert.Equal(t, []string{
		testClaude, "--continue",
		"--add-dir", "/other/api", "--add-dir", "/other/web",
		"--disallowedTools=Edit(//other/api/**)", "--disallowedTools=Edit(//other/web/**)",
	}, spawns[1].argv, "the restart keeps the conversation and carries the folders chosen since")
}
