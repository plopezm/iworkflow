package terminal

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

const testCodex = "/usr/local/bin/codex"

// newCodexTestRuntime builds the codex TUI runtime over the fake port and sets up the exit dispatch.
func newCodexTestRuntime(term *fakeTerminal) *TerminalAgentRuntime {
	runtime := NewCodexTerminalRuntime(term, testCodex)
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
	assert.Empty(t, spawns[0].env, "codex needs no environment for its TUI")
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

// On an irelay node the program is `codex` by its name, with the node's own arguments and no hook. The folders of this PC
// are not sent.
func TestCodexLaunchOnANodeStartsCodexByItsNameWithoutAHook(t *testing.T) {
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := NewCodexTerminalRuntime(term, testCodex).WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	id := newTask(t)
	options := models.LaunchOptions{AddDirs: []string{"/repos/api"}, Model: &models.LaunchModel{Model: "gpt-5.5"}}

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, options, &recordingSink{}))
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	require.Len(t, nodes.calls(), 1)
	got := nodes.calls()[0].program
	assert.Equal(t, "codex", got.Name)
	assert.Empty(t, got.Hook, "codex installs no hook on a node")
	assert.Equal(t, []string{"--model", "gpt-5.5", "--", "fix"}, got.Args, "the folders of this PC never reach the node")
	assert.Empty(t, term.spawned(), "the agent never starts on this PC")
	assert.Equal(t, "codex", runtime.NodeProgram())
}
