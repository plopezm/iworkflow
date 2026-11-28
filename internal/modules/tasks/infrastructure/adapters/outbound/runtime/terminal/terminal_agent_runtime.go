//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package terminal

import (
	"context"
	"os"
	"strings"
	"sync"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// interactiveHostEnv enables the dialogs (ask_user_*) and the activity widgets in gentle-shell, as in chat mode.
	interactiveHostEnv = "GENTLE_SHELL_INTERACTIVE_HOST"
	resumeFlag         = "--continue"
	providerFlag       = "--provider"
	modelFlag          = "--model"
	thinkingFlag       = "--thinking"
	endOfOptions       = "--"

	errAlreadyRunning   = "el agente ya está en ejecución"
	errStillStarting    = "el agente todavía se está iniciando"
	errCommandNotInTUI  = "en modo terminal el agente se maneja desde su terminal; solo el prompt inicial se envía desde la aplicación"
	errImagesInTUI      = "en modo terminal no se pueden adjuntar imágenes al prompt inicial"
	errAtPromptNotInTUI = "en modo terminal el prompt inicial no puede empezar por @: el agente lo leería como un fichero"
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
	// tail follows the side channel of the running program; nil when the runtime has none.
	tail *tailer
}

// TerminalAgentRuntime runs an agent program (pi or gentle-shell) as its own terminal UI in a session of the
// terminal module, instead of speaking its RPC protocol. The program gets no `--mode rpc`, so it starts its TUI.
//
// A fresh launch spawns nothing: the first prompt spawns the program, with the prompt as its first message. A
// resumed launch spawns at once, continuing the most recent session of the worktree (every task has its own).
// The agent takes no commands in between: the user drives it from its terminal.
type TerminalAgentRuntime struct {
	terminal outbound.InteractiveTerminal
	program  string
	// side is where the program reports its lifecycle; the zero value disables it.
	side sideChannel

	// mu guards tasks. It is never held while the terminal port or a sink is called, so the exit handler, which
	// the terminal port calls on its reaper goroutine, can always take it.
	mu    sync.Mutex
	tasks map[models.TaskID]*taskAgent
}

var _ outbound.AgentRuntime = (*TerminalAgentRuntime)(nil)

// NewTerminalAgentRuntime builds the runtime for one program over the terminal port. The ends of its sessions reach it
// through DispatchExits, which must be set up once for all the runtimes that share the port.
func NewTerminalAgentRuntime(terminal outbound.InteractiveTerminal, program string) *TerminalAgentRuntime {
	return &TerminalAgentRuntime{terminal: terminal, program: program, tasks: make(map[models.TaskID]*taskAgent)}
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

// launchArgv returns the command of the program: the resume flag, the provider and model, the thinking level and,
// when given, the first prompt. The prompt comes after `--`, so one that starts with `-` is never read as a flag.
// A prompt that starts with `@` is refused before this point: pi reads it as a file.
func launchArgv(program string, resume bool, extension string, options models.LaunchOptions, prompt *string) []string {
	argv := []string{program}
	if resume {
		argv = append(argv, resumeFlag)
	}
	if extension != "" {
		argv = append(argv, extensionFlag, extension)
	}
	if options.Model != nil {
		argv = append(argv, providerFlag, options.Model.Provider, modelFlag, options.Model.Model)
	}
	if options.Thinking != nil {
		argv = append(argv, thinkingFlag, *options.Thinking)
	}
	if prompt != nil {
		argv = append(argv, endOfOptions, *prompt)
	}
	return argv
}

// sessionEnv is the environment the program runs with: the interactive host flag, as in chat mode.
func sessionEnv(channel string) []outbound.InteractiveEnvVar {
	env := []outbound.InteractiveEnvVar{{Key: interactiveHostEnv, Value: "1"}}
	if channel != "" {
		env = append(env, outbound.InteractiveEnvVar{Key: sideChannelEnv, Value: channel})
	}
	return env
}

// checkPrompt refuses the prompts the terminal launch cannot deliver: attached images, and a prompt that pi
// would read as a file.
func checkPrompt(command models.PromptCommand) error {
	if len(command.Images) > 0 {
		return werrors.Unsupported(errImagesInTUI)
	}
	if strings.HasPrefix(command.Message, "@") {
		return werrors.Unsupported(errAtPromptNotInTUI)
	}
	return nil
}

// Start records the launch of the task. A fresh launch only records it: the first prompt spawns the program. A
// resumed launch spawns the program at once with `--continue`, and a failed spawn leaves no record behind.
func (a *TerminalAgentRuntime) Start(ctx context.Context, taskID models.TaskID, cwd string, resume bool, options models.LaunchOptions, sink inbound.AgentEventSink) error {
	a.mu.Lock()
	if current, exists := a.tasks[taskID]; exists && current.phase != phaseEnded {
		a.mu.Unlock()
		return werrors.Runtime(errAlreadyRunning)
	}
	record := &taskAgent{cwd: cwd, resume: resume, options: options, sink: sink, phase: phasePending}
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
	var extension, channel string
	var tail *tailer
	if a.side.dir != "" {
		var err error
		extension, channel, err = a.side.prepare(taskID)
		if err != nil {
			// The side channel only adds lifecycle events: without it the agent still launches, and the user drives
			// it from its terminal.
			extension, channel = "", ""
		}
	}
	if channel != "" {
		tail = startTail(channel, func(event models.AgentEvent) { //nolint:contextcheck // the tail has no request context; the event is handled detached from any request
			record.sink.Handle(context.WithoutCancel(context.Background()), taskID, event)
		})
	}
	argv := launchArgv(a.program, record.resume, extension, record.options, prompt)
	if _, err := a.terminal.Spawn(ctx, taskID, argv, sessionEnv(channel), record.cwd); err != nil {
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
	if err := checkPrompt(prompt); err != nil {
		a.mu.Unlock()
		return err
	}
	record.phase = phaseSpawning
	a.mu.Unlock()

	message := prompt.Message
	return a.spawn(ctx, taskID, record, &message)
}

// Stop ends the program of the task and waits for its end: the terminal session is closed, and the ProcessExited
// event reaches the sink before Stop returns. A pending task has no program, so it ends with no event.
func (a *TerminalAgentRuntime) Stop(ctx context.Context, taskID models.TaskID) error {
	a.mu.Lock()
	record, exists := a.tasks[taskID]
	if !exists || record.phase == phaseEnded {
		delete(a.tasks, taskID)
		a.mu.Unlock()
		return nil
	}
	if record.phase == phasePending {
		delete(a.tasks, taskID)
		a.mu.Unlock()
		return nil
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
