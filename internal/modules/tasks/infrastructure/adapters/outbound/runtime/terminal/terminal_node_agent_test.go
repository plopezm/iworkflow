package terminal

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodeAgents records the agent programs the runtime asks a node to run, and can refuse them.
type fakeNodeAgents struct {
	mu       sync.Mutex
	launched []nodeLaunch
	err      error
	// refuseHooks makes the node refuse any launch that names a hook, as a node that predates the hook kind does.
	refuseHooks bool
}

type nodeLaunch struct {
	taskID  models.TaskID
	program outbound.NodeProgram
}

func (f *fakeNodeAgents) SpawnOnNode(_ context.Context, taskID models.TaskID, program outbound.NodeProgram) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	if f.refuseHooks && program.Hook != "" {
		return "", &relayproto.RemoteError{Status: 400, Code: relayproto.CodeInvalidRequest, Message: "this node does not install the hook"}
	}
	f.launched = append(f.launched, nodeLaunch{taskID: taskID, program: program})
	return "node-session", nil
}

func (f *fakeNodeAgents) calls() []nodeLaunch {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]nodeLaunch(nil), f.launched...)
}

// nodeCtx carries the irelay node the task runs on, as the start and resume use cases set it.
func nodeCtx() context.Context {
	return outbound.WithWorktreeNode(context.Background(), "node-ana")
}

// newNodeRuntime is the Claude TUI runtime of a master with a node terminal. The master's binary and hook executable are
// set, so a test can prove the node never receives them.
func newNodeRuntime(term *fakeTerminal, nodes *fakeNodeAgents) *TerminalAgentRuntime {
	runtime := NewClaudeTerminalRuntime(term, "/usr/local/bin/claude", "/master/iworkflow")
	runtime.WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	return runtime
}

// A fresh launch on a node waits for its first prompt, then starts the agent on the node with the prompt as its message.
// The agent never starts on this PC.
func TestRemoteFreshLaunchStartsTheAgentOnTheNodeWithTheFirstPrompt(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	assert.Empty(t, nodes.calls(), "a fresh launch waits for its first prompt")

	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix the login"}))
	require.Len(t, nodes.calls(), 1)
	got := nodes.calls()[0]
	assert.Equal(t, id, got.taskID)
	assert.Equal(t, "claude", got.program.Name, "the node resolves its own claude by name, not the master's path")
	assert.Equal(t, "claude", got.program.Hook)
	assert.Equal(t, []string{"--", "fix the login"}, got.program.Args)
	assert.Empty(t, term.spawned(), "the agent never starts on this PC")
	assert.True(t, runtime.IsRunning(nodeCtx(), id))
}

// A resumed launch on a node starts at once with --continue, on the node that holds the task.
func TestRemoteResumeStartsTheAgentOnTheNodeAtOnceWithContinue(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))

	require.Len(t, nodes.calls(), 1)
	assert.Equal(t, []string{"--continue"}, nodes.calls()[0].program.Args)
	assert.Equal(t, "claude", nodes.calls()[0].program.Hook)
	assert.Empty(t, term.spawned())
}

// The arguments of a node launch carry only what the node can use: no folder of this PC (related folders are on this PC),
// no settings path of this PC, and no environment. Only the options that name the run reach the node.
func TestRemoteLaunchCarriesNoFolderOfThisPCAndNoSecret(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	options := models.LaunchOptions{AddDirs: []string{"/home/pablo/other-repo"}, Thinking: strPtr("high")}

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", true, options, &recordingSink{}))

	require.Len(t, nodes.calls(), 1)
	assert.Equal(t, []string{"--continue", "--effort", "high"}, nodes.calls()[0].program.Args)
}

// An agent the node does not run in its terminal UI is refused at once: nothing is recorded and nothing starts. The refusal
// names the agents the nodes do run.
func TestRemoteLaunchOfAnAgentWithoutANodeProgramIsRefusedAtOnce(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := NewTerminalAgentRuntime(term, "/bin/cursor", "")
	runtime.WithNodeTerminal(nodes)
	id := newTask(t)

	err := runtime.Start(nodeCtx(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{})

	require.ErrorContains(t, err, "los nodos irelay solo ejecutan Claude Code, pi y gentle-shell en modo terminal")
	assert.Empty(t, term.spawned())
	assert.Empty(t, nodes.calls())
	assert.False(t, runtime.IsRunning(nodeCtx(), id))
}

// Images are files of this PC named in the prompt, which a node cannot read: the launch is refused before the node is
// called, and the task stays pending, so a text-only prompt still starts it.
func TestRemoteLaunchWithImagesIsRefusedBeforeTheNodeIsCalled(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	err := runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "look", Images: []models.ImageAttachment{{Name: "a.png", MimeType: "image/png", Data: "AAAA"}}})

	require.ErrorContains(t, err, "adjuntar imágenes")
	assert.Empty(t, nodes.calls())
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "look"}))
	assert.Len(t, nodes.calls(), 1, "the launch stayed pending and starts with the text prompt")
}

// A node that cannot start the agent keeps the prompt pending, so the same prompt can be sent again.
func TestRemoteSpawnFailureKeepsThePromptPending(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{err: errors.New("the node is unreachable")}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.Error(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))
	nodes.err = nil
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))
	assert.Len(t, nodes.calls(), 1)
}

// The end of the agent on the node is delivered once, with its exit code, as a local agent's end is.
func TestRemoteAgentEndingDeliversProcessExitedOnce(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	sink := &recordingSink{}
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, sink))
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	term.exit(id, int32Ptr(2))

	assert.Equal(t, []models.ProcessExited{{Code: int32Ptr(2)}}, sink.exits())
	assert.False(t, runtime.IsRunning(nodeCtx(), id))
}

// PRESERVE: a launch without a node context runs on this PC exactly as before, even with a node terminal set.
func TestLocalLaunchIgnoresTheNodeTerminal(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)

	require.NoError(t, runtime.Start(context.Background(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))

	assert.Len(t, term.spawned(), 1, "the local launch spawns on this PC")
	assert.Empty(t, nodes.calls())
}

// The runtime says before any start which program its agent runs under on a node: Claude Code's name, and nothing for an
// agent without a node program or a runtime without a node terminal.
func TestRuntimeReportsTheProgramOfItsAgentOnANode(t *testing.T) {
	t.Parallel()
	claude := NewClaudeTerminalRuntime(newFakeTerminal(), "/usr/local/bin/claude", "/master/iworkflow").WithNodeTerminal(&fakeNodeAgents{})
	pi := NewTerminalAgentRuntime(newFakeTerminal(), "/usr/local/bin/pi", "pi").WithNodeTerminal(&fakeNodeAgents{})
	withoutNodes := NewClaudeTerminalRuntime(newFakeTerminal(), "/usr/local/bin/claude", "/master/iworkflow")
	noProgram := NewTerminalAgentRuntime(newFakeTerminal(), "/usr/local/bin/cursor", "").WithNodeTerminal(&fakeNodeAgents{})

	assert.Equal(t, "claude", claude.NodeProgram())
	assert.Equal(t, "pi", pi.NodeProgram())
	assert.Empty(t, withoutNodes.NodeProgram())
	assert.Empty(t, noProgram.NodeProgram())
}

// A remote task keeps its node from its launch: a command whose context carries no node still starts the agent on that
// node, and never on this PC. This is the case after a failed node spawn, when the retry comes from a context without it.
func TestRemoteRecordSendWithoutNodeContextStillStartsTheAgentOnTheNode(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "fix the login"}))

	require.Len(t, nodes.calls(), 1, "the node of the launch runs the agent, whatever the context of the command")
	assert.Equal(t, id, nodes.calls()[0].taskID)
	assert.Empty(t, term.spawned(), "a remote task never starts on this PC")
}

// After a node refuses the first spawn, the retry without the node in its context goes to the same node: the pending
// launch is still a remote one.
func TestRemoteSpawnFailureRetriedWithoutNodeContextStaysOnTheNode(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{err: errors.New("the node is unreachable")}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.Error(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))
	nodes.err = nil

	require.NoError(t, runtime.Send(context.Background(), id, models.PromptCommand{Message: "fix"}))

	require.Len(t, nodes.calls(), 1)
	assert.Empty(t, term.spawned(), "the retry never spawns the agent on this PC")
}

// The images of a remote task are refused by its record too: a command without the node in its context gets the node
// refusal, not the local one, and nothing is spawned.
func TestRemoteRecordRefusesImagesWithoutNodeContext(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	err := runtime.Send(context.Background(), id, models.PromptCommand{Message: "look", Images: []models.ImageAttachment{{Name: "a.png", MimeType: "image/png", Data: "AAAA"}}})

	require.EqualError(t, err, werrors.NodeImagesUnsupported().Error())
	assert.Empty(t, nodes.calls())
	assert.Empty(t, term.spawned())
}

// A local launch stays on this PC: a command whose context names a node does not move it to that node.
func TestLocalRecordIgnoresANodeContextOnSend(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newNodeRuntime(term, nodes)
	id := newTask(t)
	require.NoError(t, runtime.Start(context.Background(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	assert.Len(t, term.spawned(), 1, "the local task spawns on this PC")
	assert.Empty(t, nodes.calls())
}

// A pi launch on a node starts the node's own pi by its name, with the hook the node installs for it. The arguments are the
// launch's, with no extension and no environment of this PC: the node sets the side channel itself.
func TestRemotePiLaunchStartsPiOnTheNodeByItsNameWithItsHook(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newPiNodeRuntime(term, nodes, "/usr/local/bin/pi", PiNodeProgram)
	id := newTask(t)

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix the login"}))

	require.Len(t, nodes.calls(), 1)
	got := nodes.calls()[0].program
	assert.Equal(t, "pi", got.Name, "the node resolves its own pi by name, not the master's path")
	assert.Equal(t, "pi", got.Hook)
	assert.Equal(t, []string{"--", "fix the login"}, got.Args, "no -e and no side-channel path of this PC")
	assert.Empty(t, term.spawned(), "the agent never starts on this PC")
}

// gentle-shell shares pi's CLI, and its node program is gentle-shell, the name the node resolves.
func TestRemoteGentleShellLaunchStartsGentleShellOnTheNode(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newPiNodeRuntime(term, nodes, "/usr/local/bin/gentle-shell", GentleShellNodeProgram)
	id := newTask(t)

	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", true, models.LaunchOptions{}, &recordingSink{}))

	require.Len(t, nodes.calls(), 1)
	got := nodes.calls()[0].program
	assert.Equal(t, "gentle-shell", got.Name)
	assert.Equal(t, "pi", got.Hook, "gentle-shell gets the pi side channel the node installs")
	assert.Equal(t, []string{"--continue"}, got.Args)
}

// A resumed pi launch on a node continues the session of the worktree with the model and the thinking level of the launch.
func TestRemotePiResumeCarriesTheModelAndThinkingOfTheLaunch(t *testing.T) {
	t.Parallel()
	term, nodes := newFakeTerminal(), &fakeNodeAgents{}
	runtime := newPiNodeRuntime(term, nodes, "/usr/local/bin/pi", PiNodeProgram)
	options := models.LaunchOptions{Model: &models.LaunchModel{Provider: "anthropic", Model: "sonnet"}, Thinking: strPtr("high")}

	require.NoError(t, runtime.Start(nodeCtx(), newTask(t), "/wt", true, options, &recordingSink{}))

	require.Len(t, nodes.calls(), 1)
	assert.Equal(t, []string{"--continue", "--provider", "anthropic", "--model", "sonnet", "--thinking", "high"}, nodes.calls()[0].program.Args)
}

// newPiNodeRuntime is the pi (or gentle-shell) TUI runtime of a master with a node terminal. The master's binary is set, so a
// test can prove the node never receives it.
func newPiNodeRuntime(term *fakeTerminal, nodes *fakeNodeAgents, binary string, program string) *TerminalAgentRuntime {
	runtime := NewTerminalAgentRuntime(term, binary, program)
	runtime.WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	return runtime
}
