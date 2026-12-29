package terminal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const testCodex = "/usr/local/bin/codex"

// newCodexTestRuntime builds the codex TUI runtime over the fake port and sets up the exit dispatch.
func newCodexTestRuntime(term *fakeTerminal) *TerminalAgentRuntime {
	runtime := NewCodexTerminalRuntime(term, testCodex, "")
	DispatchExits(term, runtime)
	return runtime
}

// A fresh codex launch spawns nothing: the first prompt starts the TUI, after `--` so that it is never read as a flag.
func TestCodexFreshStartSpawnsTheTUIOnTheFirstPromptAfterDashDash(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	assert.Empty(t, term.spawned(), "a fresh launch must not spawn before its first prompt")
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))

	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testCodex, "--", "hola"}, spawns[0].argv)
	assert.Equal(t, "/wt", spawns[0].cwd)
	assert.Empty(t, spawns[0].env, "without a hook executable codex gets no environment")
}

// A resumed launch spawns at once with `codex resume --last`, which continues the most recent session of the folder.
func TestCodexResumeSpawnsAtOnceWithResumeLast(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testCodex, "resume", "--last"}, spawns[0].argv)
}

// The model is a `-m` flag with its slug only (codex has no provider flag), and the thinking level is the effort config key
// the CLI reads for the TUI (`codex resume` and the top level take no --effort; `-c model_reasoning_effort` is verified).
func TestCodexModelAndEffortBecomeFlagsWithoutAProviderFlag(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term)
	id := newTask(t)
	options := models.LaunchOptions{
		Model:    &models.LaunchModel{Provider: "openai", Model: "gpt-5.5"},
		Thinking: strPtr("xhigh"),
	}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, options, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "x"}))
	assert.Equal(t,
		[]string{testCodex, "--model", "gpt-5.5", "--config", "model_reasoning_effort=xhigh", "--", "x"},
		term.spawned()[0].argv)
}

// The resume keeps the model and effort of the launch, after its subcommand.
func TestCodexResumeKeepsTheModelAndEffort(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term)
	id := newTask(t)
	options := models.LaunchOptions{Model: &models.LaunchModel{Model: "gpt-6-luna"}, Thinking: strPtr("low")}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, options, &recordingSink{}))
	assert.Equal(t,
		[]string{testCodex, "resume", "--last", "--model", "gpt-6-luna", "--config", "model_reasoning_effort=low"},
		term.spawned()[0].argv)
}

// Related projects are writable folders of the CLI: one `--add-dir` each.
func TestCodexRelatedProjectsBecomeAddDirFlags(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term)
	id := newTask(t)
	options := models.LaunchOptions{AddDirs: []string{"/repos/api", "/repos/web"}}

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, options, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "x"}))
	assert.Equal(t,
		[]string{testCodex, "--add-dir", "/repos/api", "--add-dir", "/repos/web", "--", "x"},
		term.spawned()[0].argv)
}

// A first prompt that is a codex subcommand would run it instead of the TUI: it gets a leading space, as a message.
func TestCodexPromptThatIsASubcommandIsDeliveredAsAMessage(t *testing.T) {
	for _, prompt := range []string{"login", "resume", "exec", "debug", "help", "fork"} {
		term := newFakeTerminal()
		runtime := newCodexTestRuntime(term)
		id := newTask(t)
		require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
		require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: prompt}))
		assert.Equal(t, []string{testCodex, "--", " " + prompt}, term.spawned()[0].argv, prompt)
	}
}

// A prompt that starts with a dash is a message after `--`, never a flag: it passes unchanged.
func TestCodexPromptStartingWithDashIsNeverAFlag(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "--dangerously-bypass-approvals-and-sandbox"}))
	assert.Equal(t,
		[]string{testCodex, "--", "--dangerously-bypass-approvals-and-sandbox"},
		term.spawned()[0].argv)
}

// Codex reports no lifecycle here: no side channel is installed, so the launch carries no hook flag or event variable, even
// when the runtime has a side channel folder.
func TestCodexLaunchCarriesNoSideChannel(t *testing.T) {
	term := newFakeTerminal()
	runtime := newCodexTestRuntime(term).WithSideChannel(t.TempDir())
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))
	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, []string{testCodex, "resume", "--last"}, spawns[0].argv)
	assert.Empty(t, spawns[0].env)
}

// On an irelay node the program is `codex` by its name, with the node's own arguments, and the node installs its codex hook.
// The folders of this PC are not sent.
func TestCodexLaunchOnANodeStartsCodexByItsNameWithTheCodexHook(t *testing.T) {
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := NewCodexTerminalRuntime(term, testCodex, "").WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	id := newTask(t)
	options := models.LaunchOptions{AddDirs: []string{"/repos/api"}, Model: &models.LaunchModel{Model: "gpt-5.5"}}

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, options, &recordingSink{}))
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	require.Len(t, nodes.calls(), 1)
	got := nodes.calls()[0].program
	assert.Equal(t, "codex", got.Name)
	assert.Equal(t, "codex", got.Hook, "the node installs the codex hook in its own codex home")
	assert.Equal(t, []string{"--model", "gpt-5.5", "--", "fix"}, got.Args, "the folders of this PC never reach the node")
	assert.Empty(t, term.spawned(), "the agent never starts on this PC")
	assert.Equal(t, "codex", runtime.NodeProgram())
}

// newCodexHookRuntime builds the codex TUI runtime with the side channel folder of the test and a hook executable. The codex
// home is a temporary one, so the test never touches the config of the user.
func newCodexHookRuntime(t *testing.T, term *fakeTerminal, side string) *TerminalAgentRuntime {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	runtime := NewCodexTerminalRuntime(term, testCodex, "/opt/iwf/iworkflow").WithSideChannel(side)
	DispatchExits(term, runtime)
	return runtime
}

// A codex launch gets the events file of its task in its environment, and its hooks are in the codex home.
func TestCodexLaunchGivesTheTaskItsEventsFileInTheEnvironment(t *testing.T) {
	term, side := newFakeTerminal(), t.TempDir()
	runtime := newCodexHookRuntime(t, term, side)
	id := newTask(t)
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))

	spawns := term.spawned()
	require.Len(t, spawns, 1)
	events := filepath.Join(side, id.String(), eventsFileName)
	assert.Equal(t, []outbound.InteractiveEnvVar{{Key: sideChannelEnv, Value: events}}, spawns[0].env)
	assert.Equal(t, []string{testCodex, "--", "hola"}, spawns[0].argv, "the hooks add no argument: they are in the config")
	config, err := os.ReadFile(filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"))
	require.NoError(t, err)
	assert.Contains(t, string(config), "command = \"'/opt/iwf/iworkflow' side-channel codex --event Stop\"")
}

// What the codex hooks append to the events file of the task reaches the sink as the events of the run.
func TestCodexHookEventsReachTheSinkAsRunEvents(t *testing.T) {
	term, side := newFakeTerminal(), t.TempDir()
	runtime := newCodexHookRuntime(t, term, side)
	id := newTask(t)
	sink := &recordingSink{}
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, sink))
	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))
	events := term.spawned()[0].env[0].Value

	require.NoError(t, appendLine(events, `{"type":"agent_start"}`))
	require.NoError(t, appendLine(events, `{"type":"agent_settled"}`))

	require.Eventually(t, func() bool { return len(sink.all()) == 2 }, 2*time.Second, 20*time.Millisecond)
	assert.Equal(t, []models.AgentEvent{models.RunStarted{}, models.RunSettled{}}, sink.all())
}

// When the codex config cannot take the hooks (here a hooks table in a form the block cannot join), the launch still starts,
// with no events file in its environment: the hooks only add events.
func TestCodexLaunchStartsWithoutHooksWhenTheConfigCannotTakeThem(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"), []byte("hooks.Stop = []\n"), 0o600))
	term := newFakeTerminal()
	runtime := NewCodexTerminalRuntime(term, testCodex, "/opt/iwf/iworkflow").WithSideChannel(t.TempDir())
	DispatchExits(term, runtime)
	id := newTask(t)
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))

	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Empty(t, spawns[0].env, "no hook, no events file")
	config, err := os.ReadFile(filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "hooks.Stop = []\n", string(config), "the user's config is not touched")
}

// The codex config is shared by every codex session of the user: the hook command is the same for every task.
func TestCodexHookCommandIsTheSameForEveryTask(t *testing.T) {
	term, side := newFakeTerminal(), t.TempDir()
	runtime := newCodexHookRuntime(t, term, side)
	for range 2 {
		id := newTask(t)
		require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
		require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "hola"}))
	}
	config, err := os.ReadFile(filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, len(sidechannel.CodexHookEvents()), strings.Count(string(config), "command = "), "one hook per event, and the second launch found the block it wrote")
	assert.Equal(t, 1, strings.Count(string(config), codexBeginMarkerForTest))
}

// codexBeginMarkerForTest is the marker that opens the block iworkflow owns in the codex config.
const codexBeginMarkerForTest = "# >>> iworkflow codex status hooks >>>"

// appendLine appends one line to the events file of a task, the way a hook does.
func appendLine(path string, line string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(line + "\n"); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// A node that predates the codex hook refuses the launch before it starts anything: the launch goes on without the hook.
func TestCodexLaunchOnAnOlderNodeGoesWithoutTheHook(t *testing.T) {
	term, nodes := newFakeTerminal(), &fakeNodeAgents{refuseHooks: true}
	runtime := NewCodexTerminalRuntime(term, testCodex, "/opt/iwf/iworkflow").WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	require.Len(t, nodes.calls(), 1)
	assert.Empty(t, nodes.calls()[0].program.Hook)
	assert.Equal(t, []string{"--", "fix"}, nodes.calls()[0].program.Args)
}
