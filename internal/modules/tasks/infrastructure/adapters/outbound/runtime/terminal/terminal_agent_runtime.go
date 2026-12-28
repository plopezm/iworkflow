//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package terminal

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"sync"
	"unicode/utf16"

	"iworkflow/internal/core/env"
	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// maxLaunchPromptBytes caps the quoted prompt on POSIX. The program is launched with `sh -c "exec ... '<prompt>'"`,
	// one argument the kernel limits to 128 KiB (MAX_ARG_STRLEN).
	maxLaunchPromptBytes = 120_000
	// maxLaunchPromptUnits caps it on Windows, where the whole command line, shell and flags included, is limited to
	// 32,767 UTF-16 units by CreateProcess; the rest is left for the shell path and the flags.
	maxLaunchPromptUnits = 30_000
)

// promptFitsTheLaunch reports whether the prompt, quoted for the shell of flavor, fits the command line limit.
// A longer one would fail the launch with no clear message.
func promptFitsTheLaunch(flavor env.ShellFlavor, prompt string) bool {
	quoted := flavor.Quote(prompt)
	if flavor == env.PowerShell {
		return len(utf16.Encode([]rune(quoted))) <= maxLaunchPromptUnits
	}
	return len(quoted) <= maxLaunchPromptBytes
}

const (
	// interactiveHostEnv enables the dialogs (ask_user_*) and the activity widgets in gentle-shell, as in chat mode.
	interactiveHostEnv = "GENTLE_SHELL_INTERACTIVE_HOST"
	resumeFlag         = "--continue"
	providerFlag       = "--provider"
	modelFlag          = "--model"
	thinkingFlag       = "--thinking"
	endOfOptions       = "--"

	errAlreadyRunning  = "el agente ya está en ejecución"
	errStillStarting   = "el agente todavía se está iniciando"
	errCommandNotInTUI = "en modo terminal el agente se maneja desde su terminal; solo el prompt inicial se envía desde la aplicación"
	errPromptTooLong   = "el prompt es demasiado largo para lanzar el agente en modo terminal: acórtalo o cambia a otro modo"
	errImagesInTUI     = "en modo terminal no se pueden adjuntar imágenes: falta la carpeta privada de la tarea"
)

// phase is where the program of one task stands.
type phase uint8

const (
	// phasePending: the launch is recorded, the program is not spawned yet; the first prompt spawns it.
	phasePending phase = iota
	// phaseSpawning: the program is being spawned; no other launch or command may enter.
	phaseSpawning
	// phaseRunning: the program is alive in its terminal session.
	phaseRunning
	// phaseEnded: the program ended, or the agent was stopped. Nothing else is delivered for it.
	phaseEnded
)

// taskAgent is the launch record and the state of the agent of one task.
type taskAgent struct {
	cwd     string
	resume  bool
	options models.LaunchOptions
	sink    inbound.AgentEventSink
	phase   phase
	// node is the irelay node the program runs on, fixed when the launch is recorded; empty for this PC. Every later spawn
	// and command routes by it, never by the context of the call: a context without the node must not move the agent to
	// this PC.
	node string
	// tail follows the side channel of the running program; nil when the runtime has none.
	tail *tailer
}

// TerminalAgentRuntime runs an agent program (pi, gentle-shell or claude) as its own terminal UI in a session of the
// terminal module, instead of speaking its RPC or stream protocol. The program is started without its print or RPC
// mode, so it starts its TUI.
//
// A fresh launch spawns nothing: the first prompt spawns the program, with the prompt as its first message. A
// resumed launch spawns at once, continuing the most recent session of the worktree (every task has its own).
// The agent takes no commands in between: the user drives it from its terminal.
type TerminalAgentRuntime struct {
	terminal outbound.InteractiveTerminal
	profile  profile
	// side is where the program reports its lifecycle; the zero value disables it.
	side sideChannel
	// nodes runs the agents of the tasks that run on an irelay node, in a terminal session of the node. Nil refuses them.
	nodes outbound.NodeAgentTerminal

	// mu guards tasks. It is never held while the terminal port or a sink is called, so the exit handler, which
	// the terminal port calls on its reaper goroutine, can always take it.
	mu    sync.Mutex
	tasks map[models.TaskID]*taskAgent
}

var _ outbound.AgentRuntime = (*TerminalAgentRuntime)(nil)

// The names pi and gentle-shell have on an irelay node: the node resolves them on its own PATH, so the binary of this PC
// never reaches it.
const (
	PiNodeProgram          = "pi"
	GentleShellNodeProgram = "gentle-shell"
)

// NewTerminalAgentRuntime builds the runtime for pi (or gentle-shell) over the terminal port. binary is the program of this
// PC; nodeProgram is the name the program has on an irelay node, or "" for an agent that cannot run there. The ends of its
// sessions reach it through DispatchExits, which must be set up once for all the runtimes that share the port.
func NewTerminalAgentRuntime(terminal outbound.InteractiveTerminal, binary string, nodeProgram string) *TerminalAgentRuntime {
	return newTerminalRuntime(terminal, piProfile(binary, nodeProgram))
}

// NewClaudeTerminalRuntime builds the runtime for Claude Code's TUI over the terminal port. hookExecutable is the
// executable the Claude hooks run to report the lifecycle; empty means the launches carry no side channel.
func NewClaudeTerminalRuntime(terminal outbound.InteractiveTerminal, binary, hookExecutable string) *TerminalAgentRuntime {
	return newTerminalRuntime(terminal, claudeProfile(binary, hookExecutable))
}

func newTerminalRuntime(terminal outbound.InteractiveTerminal, p profile) *TerminalAgentRuntime {
	return &TerminalAgentRuntime{terminal: terminal, profile: p, tasks: make(map[models.TaskID]*taskAgent)}
}

// WithNodeTerminal lets the runtime run the agents of the tasks that run on an irelay node: a launch whose context names
// the node is started there, through nodes, and never on this PC. It must be called before the runtime is used.
func (a *TerminalAgentRuntime) WithNodeTerminal(nodes outbound.NodeAgentTerminal) *TerminalAgentRuntime {
	a.nodes = nodes
	return a
}

// canRunOnNode reports whether the program of this runtime can run on an irelay node.
func (a *TerminalAgentRuntime) canRunOnNode() bool {
	return a.nodes != nil && a.profile.nodeProgram != ""
}

// NodeProgram is the name the node resolves the program of this runtime by, or "" when it cannot run on a node. It is asked
// before a task is claimed.
func (a *TerminalAgentRuntime) NodeProgram() string {
	if !a.canRunOnNode() {
		return ""
	}
	return a.profile.nodeProgram
}

// WithSideChannel makes the program load an extension that reports its lifecycle (run started, run settled,
// waiting for the user) to a private file per task under dir, which the runtime follows and delivers to the sink.
// It must be called before the runtime is used.
func (a *TerminalAgentRuntime) WithSideChannel(dir string) *TerminalAgentRuntime {
	a.side = sideChannel{dir: dir}
	return a
}

// DispatchExits sets the single exit handler of the terminal port: each program ending is offered to every runtime,
// and only the one that owns the task delivers it. Two runtimes sharing one port must both be given here, since a
// second SetExitHandler would replace the first.
func DispatchExits(terminal outbound.InteractiveTerminal, runtimes ...*TerminalAgentRuntime) {
	terminal.SetExitHandler(func(taskID models.TaskID, exitCode *int32) {
		for _, runtime := range runtimes {
			runtime.programExited(taskID, exitCode)
		}
	})
}

// Start records the launch of the task. A fresh launch only records it: the first prompt spawns the program. A
// resumed launch spawns the program at once with `--continue`, and a failed spawn leaves no record behind.
func (a *TerminalAgentRuntime) Start(ctx context.Context, taskID models.TaskID, cwd string, resume bool, options models.LaunchOptions, sink inbound.AgentEventSink) error {
	node := outbound.WorktreeNodeOf(ctx)
	if node != "" && !a.canRunOnNode() {
		return werrors.NodeAgentUnsupported()
	}
	a.mu.Lock()
	if current, exists := a.tasks[taskID]; exists && current.phase != phaseEnded {
		a.mu.Unlock()
		return werrors.Runtime(errAlreadyRunning)
	}
	record := &taskAgent{cwd: cwd, resume: resume, options: options, sink: sink, phase: phasePending, node: node}
	if !resume {
		a.tasks[taskID] = record
		a.mu.Unlock()
		return nil
	}
	record.phase = phaseSpawning
	a.tasks[taskID] = record
	a.mu.Unlock()

	if err := a.spawn(ctx, taskID, record, nil); err != nil {
		a.mu.Lock()
		if a.tasks[taskID] == record {
			delete(a.tasks, taskID)
		}
		a.mu.Unlock()
		return err
	}
	return nil
}

// spawn starts the program of the task in its session. The caller has set the record to phaseSpawning. On success
// the record is running, unless the program already ended while the spawn returned.
func (a *TerminalAgentRuntime) spawn(ctx context.Context, taskID models.TaskID, record *taskAgent, prompt *string) error {
	if record.node != "" {
		return a.spawnOnNode(ctx, taskID, record, prompt)
	}
	var launch channelLaunch
	var events string
	if a.side.dir != "" && a.profile.install != nil {
		prepared, file, err := a.side.prepare(taskID, a.profile.install)
		if err != nil {
			// The side channel only adds lifecycle events: without it the agent still launches, and the user drives
			// it from its terminal.
			prepared, file = channelLaunch{}, ""
		}
		launch, events = prepared, file
	}
	var tail *tailer
	if events != "" {
		tail = startTail(events, func(event models.AgentEvent) { //nolint:contextcheck // the tail has no request context; the event is handled detached from any request
			record.sink.Handle(context.WithoutCancel(context.Background()), taskID, event)
		})
	}
	if prompt != nil {
		guarded := a.profile.guardPrompt(*prompt)
		prompt = &guarded
	}
	argv := append([]string{a.profile.binary}, a.profile.flags(record.resume, launch, record.options, prompt)...)
	env := append(slices.Clone(a.profile.env), launch.env...)
	if _, err := a.terminal.Spawn(ctx, taskID, argv, env, record.cwd, a.limitsOf(record.options)); err != nil {
		if tail != nil {
			tail.stop()
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if record.phase == phaseSpawning {
			record.phase = phasePending
		}
		return err
	}
	a.mu.Lock()
	ended := record.phase == phaseEnded
	if !ended {
		record.tail = tail
	}
	a.mu.Unlock()
	if ended && tail != nil {
		// The program ended while Spawn returned: nobody else owns the tail, so it ends here.
		tail.stop()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if record.phase == phaseSpawning {
		record.phase = phaseRunning
	}
	return nil
}

// Send delivers the first prompt of a pending task, which spawns the program with the prompt as its message. Every
// other command is refused: the user drives a running agent from its terminal.
func (a *TerminalAgentRuntime) Send(ctx context.Context, taskID models.TaskID, command models.AgentCommand) error {
	a.mu.Lock()
	record, exists := a.tasks[taskID]
	if !exists || record.phase == phaseEnded {
		a.mu.Unlock()
		return werrors.AgentNotRunning()
	}
	prompt, isPrompt := command.(models.PromptCommand)
	if !isPrompt || record.phase != phasePending {
		a.mu.Unlock()
		return werrors.Unsupported(errCommandNotInTUI)
	}
	if record.node != "" && len(prompt.Images) > 0 {
		a.mu.Unlock()
		return werrors.NodeImagesUnsupported()
	}
	record.phase = phaseSpawning
	a.mu.Unlock()

	message, err := a.attachImages(taskID, prompt)
	if err != nil {
		a.mu.Lock()
		record.phase = phasePending
		a.mu.Unlock()
		return err
	}
	if !promptFitsTheLaunch(env.NativeFlavor(), a.profile.guardPrompt(message)) {
		a.mu.Lock()
		record.phase = phasePending
		a.mu.Unlock()
		return werrors.Unsupported(errPromptTooLong)
	}
	return a.spawn(ctx, taskID, record, &message)
}

// spawnOnNode starts the agent of the task on its irelay node, in the worktree there. The arguments are the profile's
// without the folders of this PC: the related folders are on this PC, so the node never receives them. The node installs
// its own hook and resolves the program by its name, so this PC sends no path and no secret. A refused start leaves the
// launch as it was: pending for a first prompt, and removed by Start for a resume.
func (a *TerminalAgentRuntime) spawnOnNode(ctx context.Context, taskID models.TaskID, record *taskAgent, prompt *string) error {
	if !a.canRunOnNode() {
		return werrors.NodeAgentUnsupported()
	}
	var message *string
	if prompt != nil {
		guarded := a.profile.guardPrompt(*prompt)
		message = &guarded
	}
	options := record.options
	options.AddDirs = nil
	args := a.profile.flags(record.resume, channelLaunch{}, options, message)
	// The call carries the node of the launch, as the launch that recorded it did.
	nodeCtx := outbound.WithWorktreeNode(ctx, record.node)
	program := outbound.NodeProgram{Name: a.profile.nodeProgram, Args: args, Hook: a.profile.nodeHook}
	_, err := a.nodes.SpawnOnNode(nodeCtx, taskID, program)
	if program.Hook == codexNodeHook && refusedAsInvalid(err) {
		// Only the codex hook is retried: a node that predates it refuses before it starts anything, and the program runs
		// without the hook. The lost status events are logged, so the missing side channel is not silent.
		slog.Warn("codex status hooks skipped: the irelay node predates the codex hook kind; the task runs without status events", "task_id", taskID.String(), "node_program", program.Name)
		program.Hook = ""
		_, err = a.nodes.SpawnOnNode(nodeCtx, taskID, program)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if record.phase == phaseSpawning {
			record.phase = phasePending
		}
		return err
	}
	if record.phase == phaseSpawning {
		record.phase = phaseRunning
	}
	return nil
}

// refusedAsInvalid reports whether a node refused a launch as an invalid request, which it does before it starts the program.
func refusedAsInvalid(err error) bool {
	var refused *relayproto.RemoteError
	return errors.As(err, &refused) && refused.Code == relayproto.CodeInvalidRequest
}

// Stop ends the program of the task and waits for its end: the terminal session is closed, and the ProcessExited
// event reaches the sink before Stop returns. A pending task has no program, so it ends with no event.
func (a *TerminalAgentRuntime) Stop(ctx context.Context, taskID models.TaskID) error {
	a.mu.Lock()
	record, exists := a.tasks[taskID]
	if !exists || record.phase == phaseEnded || record.phase == phasePending {
		delete(a.tasks, taskID)
		a.mu.Unlock()
		// No program runs, but the terminal port still keeps the ended session of an earlier launch for the page.
		return a.terminal.Close(ctx, taskID)
	}
	if record.phase == phaseSpawning {
		// Closing now would miss the session the spawn is about to register, and leave the program running.
		a.mu.Unlock()
		return werrors.Runtime(errStillStarting)
	}
	a.mu.Unlock()

	if err := a.terminal.Close(ctx, taskID); err != nil {
		return err
	}
	a.mu.Lock()
	ended := record.phase == phaseEnded
	record.phase = phaseEnded
	sink := record.sink
	tail := record.tail
	if a.tasks[taskID] == record {
		delete(a.tasks, taskID)
	}
	a.mu.Unlock()
	if tail != nil {
		tail.stop()
	}
	a.removeSideChannel(taskID, record)
	if !ended {
		sink.Handle(context.WithoutCancel(ctx), taskID, models.ProcessExited{Code: nil})
	}
	return nil
}

// programExited is the exit handler of the terminal port. It delivers ProcessExited once per launch, to the sink of
// the launch, unless Stop already did.
func (a *TerminalAgentRuntime) programExited(taskID models.TaskID, exitCode *int32) {
	a.mu.Lock()
	record, exists := a.tasks[taskID]
	if !exists || record.phase == phaseEnded {
		a.mu.Unlock()
		return
	}
	record.phase = phaseEnded
	sink := record.sink
	tail := record.tail
	a.mu.Unlock()
	if tail != nil {
		tail.stop() // what the program wrote before it ended reaches the sink before its exit
	}
	a.removeSideChannel(taskID, record)
	sink.Handle(context.WithoutCancel(context.Background()), taskID, models.ProcessExited{Code: exitCode}) //nolint:contextcheck // the terminal port reports the end with no request context; the event is handled detached from any request
}

// removeSideChannel deletes the private folder of the task once its program ended. A newer launch of the same task
// owns the folder from the moment its record is registered, so the folder stays then.
func (a *TerminalAgentRuntime) removeSideChannel(taskID models.TaskID, ended *taskAgent) {
	if a.side.dir == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if current, exists := a.tasks[taskID]; exists && current != ended {
		return
	}
	_ = os.RemoveAll(a.side.folder(taskID)) // best effort: a folder left behind holds only the events of a finished run
	_ = os.RemoveAll(a.side.imagesFolder(taskID))
}

// StopAll stops every task of the runtime. It is best effort: a failure does not stop the others.
func (a *TerminalAgentRuntime) StopAll(ctx context.Context) {
	a.mu.Lock()
	ids := make([]models.TaskID, 0, len(a.tasks))
	for id := range a.tasks {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, id := range ids {
		_ = a.Stop(ctx, id) // best effort: each failure is left to the terminal port, which keeps the session for a retry
	}
}

// IsRunning reports whether the task has a launch that has not ended. A pending launch counts as running: it is
// waiting for its first prompt.
func (a *TerminalAgentRuntime) IsRunning(_ context.Context, taskID models.TaskID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	record, exists := a.tasks[taskID]
	return exists && record.phase != phaseEnded
}

// Subagents is empty: the terminal UI of the agent is the only view of its activity.
func (a *TerminalAgentRuntime) Subagents(_ context.Context, _ models.TaskID) []models.SubagentTask {
	return nil
}

// Capabilities declares nothing a command can do: the agent is driven from its terminal. Resume is kept, since
// the next launch continues the session of the worktree.
func (a *TerminalAgentRuntime) Capabilities(_ models.TaskID) models.AgentCapabilities {
	return models.AgentCapabilities{Resume: true}
}

// RuntimeCapabilities declares the launch options the terminal launch honors: the model, the thinking level and
// the resume. The commands stay off, as in Capabilities.
func (a *TerminalAgentRuntime) RuntimeCapabilities(_ *models.RuntimeID) models.AgentCapabilities {
	return models.AgentCapabilities{ModelSelection: true, ThinkingLevels: true, Resume: true}
}

// SessionOf is the terminal session of the task, when it has one. The terminal port keeps it after the program ends.
func (a *TerminalAgentRuntime) SessionOf(taskID models.TaskID) (string, bool) {
	return a.terminal.SessionOf(taskID)
}

// limitsOf returns the resource limits of a launch: none when the general switch turned them off.
func (a *TerminalAgentRuntime) limitsOf(options models.LaunchOptions) models.ResourceLimits {
	if options.LimitsDisabled {
		return models.ResourceLimits{}
	}
	return options.Limits
}

// NewCodexTerminalRuntime builds the runtime for the Codex TUI over the terminal port. hookExecutable is the binary the codex
// hooks run to report the status of a task (see installCodexHooks); empty means the launches carry no side channel. The
// runtime can run on an irelay node by its name.
func NewCodexTerminalRuntime(terminal outbound.InteractiveTerminal, binary, hookExecutable string) *TerminalAgentRuntime {
	return newTerminalRuntime(terminal, codexProfile(binary, hookExecutable))
}
