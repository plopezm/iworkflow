//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sync"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// chosenRuntime is the adapter that serves a task and the generation of the start that recorded it. btw is the adapter
// that answers the btw questions of the task: the one of its runtime, nil when the runtime has none or the task runs in a
// terminal.
type chosenRuntime struct {
	generation uint64
	runtime    models.RuntimeID
	adapter    outbound.AgentRuntime
	btw        outbound.BtwRuntime
}

// AgentRuntimeRouter sends each task to the runtime its launch options select (the default when none),
// and remembers that choice so every later operation of the task reaches the same adapter.
//
// SEAM for slices F2-F4. A runtime protocol plugs in as an outbound.AgentRuntime. A process-based one
// is built on ProcessRuntime: it supplies a LineCodec per process and a LaunchSpec per launch, delegates
// Start/Send/Stop/StopAll/IsRunning to the ProcessRuntime, and answers Subagents, Capabilities and
// RuntimeCapabilities itself. The composition root registers each adapter under its RuntimeID. The
// router never looks inside an adapter, so it stays the same for every protocol.
type AgentRuntimeRouter struct {
	runtimes map[models.RuntimeID]outbound.AgentRuntime
	// interactive holds the adapters that run the agent's own terminal UI, by runtime. A launch with Interactive set
	// uses one of them when its runtime has one; otherwise it runs in chat.
	interactive map[models.RuntimeID]outbound.AgentRuntime
	// btw holds the adapters that answer the btw questions, by runtime. Each one forks the sessions of its own runtime.
	btw map[models.RuntimeID]outbound.BtwRuntime
	// resolver replaces a requested runtime that is not installed by one that is, or explains that none is. Nil keeps
	// the requested runtime as it is.
	resolver RuntimeResolver

	// mu guards chosen, starting, generation and noInteractive. It is never held while an adapter is called, so an
	// adapter may call back into the router (see TestRouterStopDoesNotPruneAnEntryRecreatedByAConcurrentStart).
	mu            sync.Mutex
	chosen        map[models.TaskID]chosenRuntime
	starting      map[models.TaskID]struct{}
	generation    uint64
	noInteractive map[models.RuntimeID]struct{}
}

// RuntimeResolver maps the runtime a launch asks for to the one that can run on this machine: the same one when it is
// installed, the first installed alternative otherwise, or an error when no agent is installed at all.
type RuntimeResolver func(ctx context.Context, requested models.RuntimeID) (models.RuntimeID, error)

// WithResolver sets the resolver applied to every launch. It returns the router for chaining.
func (r *AgentRuntimeRouter) WithResolver(resolver RuntimeResolver) *AgentRuntimeRouter {
	r.resolver = resolver
	return r
}

// NewAgentRuntimeRouter registers the runtimes. It fails when an adapter is nil, since a nil adapter would fail on
// its first call. There is no default runtime: a launch that names none is rejected.
func NewAgentRuntimeRouter(runtimes map[models.RuntimeID]outbound.AgentRuntime) (*AgentRuntimeRouter, error) {
	for id, adapter := range runtimes {
		if adapter == nil {
			return nil, werrors.Unsupported("runtime sin adaptador: " + id.String())
		}
	}
	return &AgentRuntimeRouter{
		runtimes: maps.Clone(runtimes),
		chosen:   make(map[models.TaskID]chosenRuntime),
		starting: make(map[models.TaskID]struct{}),
	}, nil
}

// WithInteractive registers the adapters that run the agent's own terminal UI, by runtime. Each must be a runtime
// already registered; a launch with Interactive set uses it instead of the chat adapter.
func (r *AgentRuntimeRouter) WithInteractive(adapters map[models.RuntimeID]outbound.AgentRuntime) (*AgentRuntimeRouter, error) {
	for id, adapter := range adapters {
		if adapter == nil {
			return nil, werrors.Unsupported("runtime interactivo sin adaptador: " + id.String())
		}
		if _, registered := r.runtimes[id]; !registered {
			return nil, werrors.Unsupported("runtime interactivo no registrado: " + id.String())
		}
	}
	r.interactive = maps.Clone(adapters)
	return r, nil
}

// WithBtw registers the adapters that answer btw questions, by runtime. Each must be a runtime already registered: a task
// is answered by the adapter of the runtime it was started with (see Ask), so a runtime without one has no btw.
func (r *AgentRuntimeRouter) WithBtw(adapters map[models.RuntimeID]outbound.BtwRuntime) (*AgentRuntimeRouter, error) {
	for id, adapter := range adapters {
		if adapter == nil {
			return nil, werrors.Unsupported("runtime btw sin adaptador: " + id.String())
		}
		if _, registered := r.runtimes[id]; !registered {
			return nil, werrors.Unsupported("runtime btw no registrado: " + id.String())
		}
	}
	r.btw = maps.Clone(adapters)
	return r, nil
}

// btwFor returns the btw adapter a task started on runtime id gets. A launch that runs in a terminal (adapter is not the
// chat adapter of its runtime) gets none: btw answers only the chat sessions, as it does for claude.
func (r *AgentRuntimeRouter) btwFor(id models.RuntimeID, adapter outbound.AgentRuntime) outbound.BtwRuntime {
	if adapter != r.runtimes[id] {
		return nil
	}
	return r.btw[id]
}

// resolve returns the adapter the launch options select. An interactive launch takes the terminal adapter of its
// runtime when there is one; any other runtime runs in chat, and the fallback is logged once per runtime.
//
// A resolver, when set, first swaps a runtime that is not installed for an installed one. The swap is silent for the
// user and logged once per launch; the model and thinking level chosen for the original runtime are dropped, because
// they may not exist in the replacement, which then uses its own defaults.
//
// swappedFrom is the runtime the launch asked for when it was replaced, nil otherwise. runtimeID is the runtime the
// launch runs on: the one the adapter belongs to, whether it is the chat or the terminal adapter of that runtime.
func (r *AgentRuntimeRouter) resolve(ctx context.Context, options models.LaunchOptions) (adapter outbound.AgentRuntime, runtimeID models.RuntimeID, resolvedOptions models.LaunchOptions, swappedFrom *models.RuntimeID, err error) {
	var id models.RuntimeID
	if options.Runtime != nil {
		id = *options.Runtime
	}
	// A launch of a task on an irelay node runs on the node: the node has its own agents, so this PC's resolver does not
	// decide for it, and a chat launch has no node to run on, so it is refused before any adapter is asked.
	onNode := outbound.WorktreeNodeOf(ctx) != ""
	if onNode && !options.Interactive {
		return nil, id, options, nil, werrors.NodeChatUnsupported()
	}
	if (r.resolver == nil || onNode) && id.String() == "" {
		return nil, id, options, nil, werrors.NoAgentChosen()
	}
	if r.resolver != nil && !onNode {
		resolved, resolveErr := r.resolver(ctx, id)
		if resolveErr != nil {
			return nil, id, options, nil, resolveErr
		}
		if resolved != id {
			requested := id
			swappedFrom = &requested
			slog.Info("the requested agent is not installed; using another one", "requested", id.String(), "using", resolved.String())
			id = resolved
			options.Runtime = &resolved
			options.Model = nil
			options.Thinking = nil
		}
	}
	adapter, registered := r.runtimes[id]
	if !registered {
		return nil, id, options, nil, werrors.Unsupported("runtime de agente desconocido: " + id.String())
	}
	if !options.Interactive {
		return adapter, id, options, swappedFrom, nil
	}
	if terminal, ok := r.interactive[id]; ok {
		return terminal, id, options, swappedFrom, nil
	}
	r.logChatFallback(id)
	return adapter, id, options, swappedFrom, nil
}

// logChatFallback logs once per runtime that an interactive launch runs in chat, because the runtime has no terminal UI.
func (r *AgentRuntimeRouter) logChatFallback(id models.RuntimeID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, logged := r.noInteractive[id]; logged {
		return
	}
	if r.noInteractive == nil {
		r.noInteractive = make(map[models.RuntimeID]struct{})
	}
	r.noInteractive[id] = struct{}{}
	slog.Info("the runtime has no terminal UI yet; the task runs in chat", "runtime", id.String())
}

// reserveStart claims the start of taskID until the returned release runs. A second start of the same
// task fails while the first one is in progress, even though no agent is recorded yet.
func (r *AgentRuntimeRouter) reserveStart(taskID models.TaskID) (func(), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, busy := r.starting[taskID]; busy {
		return nil, werrors.Runtime(errAlreadyRunning)
	}
	r.starting[taskID] = struct{}{}
	release := func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.starting, taskID)
	}
	return release, nil
}

func (r *AgentRuntimeRouter) chosenEntry(taskID models.TaskID) (chosenRuntime, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.chosen[taskID]
	return entry, ok
}

func (r *AgentRuntimeRouter) chosenAdapter(taskID models.TaskID) (outbound.AgentRuntime, bool) {
	entry, ok := r.chosenEntry(taskID)
	return entry.adapter, ok
}

// Start launches the task on the adapter its options select. A task whose recorded adapter still runs is
// rejected. The choice is recorded only once the adapter has started.
func (r *AgentRuntimeRouter) Start(ctx context.Context, taskID models.TaskID, cwd string, resume bool, options models.LaunchOptions, sink inbound.AgentEventSink) error {
	adapter, runtimeID, options, swappedFrom, err := r.resolve(ctx, options)
	if err != nil {
		return err
	}
	// The session of a task lives with the agent that ran it: the replacement has none to resume, so it starts a new one
	// and the user is told, instead of a resume that fails or silently starts from scratch.
	freshSession := swappedFrom != nil && resume
	if freshSession {
		resume = false
	}
	release, err := r.reserveStart(taskID)
	if err != nil {
		return err
	}
	defer release()
	if recorded, ok := r.chosenAdapter(taskID); ok && recorded.IsRunning(ctx, taskID) {
		return werrors.Runtime(errAlreadyRunning)
	}
	if err := adapter.Start(ctx, taskID, cwd, resume, options, sink); err != nil {
		return err
	}
	if freshSession {
		sink.Handle(ctx, taskID, models.Notice{Level: models.NoticeWarning, Message: fmt.Sprintf(
			"El agente «%s» de esta tarea no está instalado: se usa «%s» y empieza una sesión nueva, sin el historial anterior.",
			swappedFrom.String(), options.Runtime.String())})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	r.chosen[taskID] = chosenRuntime{generation: r.generation, runtime: runtimeID, adapter: adapter, btw: r.btwFor(runtimeID, adapter)}
	return nil
}

// RunningRuntime returns the runtime the task was last started on; false when none is recorded.
func (r *AgentRuntimeRouter) RunningRuntime(taskID models.TaskID) (models.RuntimeID, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.chosen[taskID]
	return entry.runtime, ok
}

// Send delivers the command to the task's adapter. A task without a recorded adapter is not running.
func (r *AgentRuntimeRouter) Send(ctx context.Context, taskID models.TaskID, command models.AgentCommand) error {
	adapter, ok := r.chosenAdapter(taskID)
	if !ok {
		return werrors.AgentNotRunning()
	}
	return adapter.Send(ctx, taskID, command)
}

// Stop stops the task at its adapter and forgets the choice only if the adapter confirmed the stop. It
// keeps the entry when the stop fails, so the stop can be retried. It forgets it only if the same
// generation is still recorded: a start that ran meanwhile keeps its entry.
func (r *AgentRuntimeRouter) Stop(ctx context.Context, taskID models.TaskID) error {
	entry, ok := r.chosenEntry(taskID)
	if !ok {
		return nil
	}
	if err := entry.adapter.Stop(ctx, taskID); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if current, recorded := r.chosen[taskID]; recorded && current.generation == entry.generation {
		delete(r.chosen, taskID)
	}
	return nil
}

// StopAll stops every adapter, not only the ones that have a recorded task: each adapter knows its own
// processes. All adapters stop concurrently, and the records are cleared afterwards since no agent is left.
func (r *AgentRuntimeRouter) StopAll(ctx context.Context) {
	var stops sync.WaitGroup
	for _, adapter := range r.runtimes {
		stops.Add(1)
		go func() {
			defer stops.Done()
			adapter.StopAll(ctx)
		}()
	}
	stops.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.chosen)
}

// IsRunning asks the task's adapter. It does not forget the choice when the answer is false: a finished agent
// still answers its capabilities, and a concurrent start may own the entry.
func (r *AgentRuntimeRouter) IsRunning(ctx context.Context, taskID models.TaskID) bool {
	adapter, ok := r.chosenAdapter(taskID)
	return ok && adapter.IsRunning(ctx, taskID)
}

var _ outbound.NodeAgents = (*AgentRuntimeRouter)(nil)

// nodeRunner is implemented by a terminal adapter that can run its agent on an irelay node: it names the program.
type nodeRunner interface {
	// NodeProgram returns the program name of the agent on a node, or "" when the agent cannot run on one.
	NodeProgram() string
}

// NodeProgram returns the name the node resolves the agent of the runtime by. Only one that has a terminal UI with a node
// program can run on a node. The terminal adapter of a runtime is the one a node task launches through.
func (r *AgentRuntimeRouter) NodeProgram(id models.RuntimeID) (string, bool) {
	terminal, ok := r.interactive[id]
	if !ok {
		return "", false
	}
	runner, ok := terminal.(nodeRunner)
	if !ok {
		return "", false
	}
	program := runner.NodeProgram()
	return program, program != ""
}

// RunsOnNode reports whether the agent of the runtime can run on an irelay node.
func (r *AgentRuntimeRouter) RunsOnNode(id models.RuntimeID) bool {
	_, runs := r.NodeProgram(id)
	return runs
}

var _ outbound.AgentProcessLocator = (*AgentRuntimeRouter)(nil)

// AgentPID returns the OS pid of the task's agent. The router does not know which adapter holds a process, and an
// adapter that has none for the task answers false, so every adapter that can tell is asked.
func (r *AgentRuntimeRouter) AgentPID(taskID models.TaskID) (int, bool) {
	for _, adapter := range r.runtimes {
		locator, ok := adapter.(outbound.AgentProcessLocator)
		if !ok {
			continue
		}
		if pid, found := locator.AgentPID(taskID); found {
			return pid, true
		}
	}
	return 0, false
}

// Subagents returns the subagent state of the task's adapter, or nothing for an unknown task.
func (r *AgentRuntimeRouter) Subagents(ctx context.Context, taskID models.TaskID) []models.SubagentTask {
	adapter, ok := r.chosenAdapter(taskID)
	if !ok {
		return nil
	}
	return adapter.Subagents(ctx, taskID)
}

var _ outbound.BtwRuntime = (*AgentRuntimeRouter)(nil)

// Ask answers a btw question with the btw adapter of the runtime the task was started with, recorded at start. A task that
// was never started has no session to fork (ErrBtwNotRunnable). A runtime without a btw adapter, or a task run in a
// terminal, cannot fork its session (ErrBtwUnsupported).
func (r *AgentRuntimeRouter) Ask(ctx context.Context, taskID models.TaskID, cwd string, sessionRef string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	entry, ok := r.chosenEntry(taskID)
	if !ok {
		return werrors.ErrBtwNotRunnable
	}
	if entry.btw == nil {
		return werrors.ErrBtwUnsupported
	}
	return entry.btw.Ask(ctx, taskID, cwd, sessionRef, question, sink)
}

// BtwAvailable tells whether the launch recorded for the task has a btw adapter. A task never started, a task run in a
// terminal and a task launched on a runtime without one have none. It is the answer for a task that names no runtime,
// whose runtime is the default it was launched with, so the launch is the only record of it.
func (r *AgentRuntimeRouter) BtwAvailable(taskID models.TaskID) bool {
	entry, ok := r.chosenEntry(taskID)
	return ok && entry.btw != nil
}

// Capabilities returns the capabilities of the task's adapter, or the minimal set for an unknown task.
func (r *AgentRuntimeRouter) Capabilities(taskID models.TaskID) models.AgentCapabilities {
	adapter, ok := r.chosenAdapter(taskID)
	if !ok {
		return models.MinimalAgentCapabilities()
	}
	return adapter.Capabilities(taskID)
}

// RuntimeCapabilities answers before any start, for the runtime a launch would use. No runtime (nil) or an unknown
// one yields the minimal set, and no adapter is asked.
func (r *AgentRuntimeRouter) RuntimeCapabilities(runtime *models.RuntimeID) models.AgentCapabilities {
	if runtime == nil {
		return models.MinimalAgentCapabilities()
	}
	id := *runtime
	adapter, registered := r.runtimes[id]
	if !registered {
		return models.MinimalAgentCapabilities()
	}
	return adapter.RuntimeCapabilities(&id)
}
