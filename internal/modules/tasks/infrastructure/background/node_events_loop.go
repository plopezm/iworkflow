package background

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/terminal"
)

const (
	// NodeEventsTick is how often the enabled nodes are read again, so a node enabled or disabled takes effect in half a
	// minute.
	NodeEventsTick time.Duration = 30 * time.Second
	// NodeEventsBackoffMin is the first wait before a node's event stream is opened again after a failure.
	NodeEventsBackoffMin time.Duration = time.Second
	// NodeEventsBackoffMax bounds the wait between two attempts to open a node's event stream.
	NodeEventsBackoffMax time.Duration = time.Minute
	// NodeWorktreeTTL is how long the active tasks of the nodes are kept before they are read again.
	NodeWorktreeTTL time.Duration = 2 * time.Second
	// NodeEventsStableStream is how long a stream must stay open before its backoff restarts, even when it delivered no
	// event: a quiet stream that stays up is healthy.
	NodeEventsStableStream time.Duration = 30 * time.Second
)

// NodeWorktreeTasks finds the active task that runs on a node in a worktree folder. The node names the worktree by its
// folder relative to the worktrees folder, so the lookup needs no path of this PC.
type NodeWorktreeTasks interface {
	TaskAt(ctx context.Context, nodeID string, worktree string) (models.TaskID, bool, error)
}

// NodeEventsConfig is what RunNodeEvents needs. Without a node catalog or without node event streams there is nothing to
// read, and RunNodeEvents returns at once.
type NodeEventsConfig struct {
	// Nodes lists the enabled nodes; the loop follows that list.
	Nodes outbound.NodeCatalog
	// Events opens the event stream of a node.
	Events outbound.NodeEvents
	// Tasks finds the task a node event belongs to.
	Tasks NodeWorktreeTasks
	// Sink receives the agent events, as the local agents' events do.
	Sink inbound.AgentEventSink
	// Sleep waits d before a stream is opened again. It returns early with the context error when ctx ends. Nil waits for
	// real; the tests inject it to see the backoff without waiting.
	Sleep func(ctx context.Context, d time.Duration) error
	// Tick is how often the enabled nodes are read again. It must be positive.
	Tick time.Duration
	// Now is the clock the open time of a stream is measured with. Nil uses the wall clock; the tests inject it.
	Now func() time.Time
	// Logger reports the streams that fail. Nil uses the default logger.
	Logger *slog.Logger
}

// RunNodeEvents follows the event streams of the enabled nodes until ctx ends, then returns nil. Each enabled node has one
// follower: it keeps a stream open, hands each event to the sink, and opens the stream again after a backoff that doubles
// from NodeEventsBackoffMin up to NodeEventsBackoffMax. The backoff restarts once a stream delivered an event or stayed open
// for NodeEventsStableStream, so a node that opens and closes at once does not get a fresh start each time, while a quiet
// stream that stays up is healthy and does not keep the wait growing. The enabled nodes are read every Tick: a node
// that is disabled or removed has its follower stopped, and a node that is enabled gets one. Stopping closes every open
// stream and waits for every follower.
func RunNodeEvents(ctx context.Context, cfg NodeEventsConfig) error {
	if cfg.Nodes == nil || cfg.Events == nil {
		return nil
	}
	if cfg.Tick <= 0 {
		return ErrNonPositiveInterval
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleepFor
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	followers := newFollowers(cfg)
	defer followers.stopAll()
	ticker := time.NewTicker(cfg.Tick)
	defer ticker.Stop()
	for {
		enabled, err := cfg.Nodes.Enabled(ctx)
		if err != nil {
			cfg.Logger.Warn("cannot list the enabled nodes", "error", err)
		} else {
			followers.reconcile(ctx, enabled)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// followers are the goroutines that follow the enabled nodes. Every one is owned here: stopAll cancels them and waits.
type followers struct {
	cfg     NodeEventsConfig
	running map[string]context.CancelFunc
	wg      sync.WaitGroup
}

func newFollowers(cfg NodeEventsConfig) *followers {
	return &followers{cfg: cfg, running: map[string]context.CancelFunc{}}
}

// reconcile starts a follower for each enabled node that has none, and stops the followers of the nodes no longer enabled.
// The followers live as long as ctx.
func (f *followers) reconcile(ctx context.Context, enabled []outbound.NodeOption) {
	wanted := make(map[string]bool, len(enabled))
	for _, node := range enabled {
		wanted[node.ID] = true
		if _, running := f.running[node.ID]; running {
			continue
		}
		nodeCtx, cancel := context.WithCancel(ctx)
		f.running[node.ID] = cancel
		f.wg.Add(1)
		go func(nodeID string) {
			defer f.wg.Done()
			follow(nodeCtx, f.cfg, nodeID)
		}(node.ID)
	}
	for nodeID, cancel := range f.running {
		if !wanted[nodeID] {
			cancel()
			delete(f.running, nodeID)
		}
	}
}

// stopAll stops every follower and waits until each one has returned.
func (f *followers) stopAll() {
	for nodeID, cancel := range f.running {
		cancel()
		delete(f.running, nodeID)
	}
	f.wg.Wait()
}

// follow keeps the event stream of one node open until ctx ends.
func follow(ctx context.Context, cfg NodeEventsConfig, nodeID string) {
	backoff := NodeEventsBackoffMin
	for {
		stream, err := cfg.Events.OpenNodeEvents(ctx, nodeID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			cfg.Logger.Warn("cannot open the event stream of a node", "node", nodeID, "error", err)
		} else if stable := readNodeStream(ctx, cfg, nodeID, stream); stable {
			backoff = NodeEventsBackoffMin
		}
		if ctx.Err() != nil {
			return
		}
		if err := cfg.Sleep(ctx, backoff); err != nil {
			return
		}
		backoff = min(2*backoff, NodeEventsBackoffMax)
	}
}

// readNodeStream hands the events of one stream to the sink until the stream fails or ctx ends. The stream is closed when
// it returns. It reports whether the stream is stable: it delivered at least one event, or it stayed open for
// NodeEventsStableStream.
func readNodeStream(ctx context.Context, cfg NodeEventsConfig, nodeID string, stream outbound.NodeEventStream) bool {
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer func() {
		stop()
		_ = stream.Close()
	}()
	started := cfg.Now()
	delivered := false
	for {
		event, err := stream.Next()
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, io.EOF) {
				cfg.Logger.Warn("the event stream of a node failed", "node", nodeID, "error", err)
			}
			return delivered || cfg.Now().Sub(started) >= NodeEventsStableStream
		}
		delivered = true
		handleNodeEvent(ctx, cfg, nodeID, event)
	}
}

// handleNodeEvent gives the sink the agent event of a node event, for the task of its worktree. An event whose worktree no
// active task holds, and a payload that is not an agent event, are dropped.
func handleNodeEvent(ctx context.Context, cfg NodeEventsConfig, nodeID string, event outbound.NodeEvent) {
	if event.Missed > 0 {
		cfg.Logger.Warn("the node did not deliver some agent events", "node", nodeID, "missed", event.Missed)
	}
	taskID, found, err := cfg.Tasks.TaskAt(ctx, nodeID, event.Worktree)
	if err != nil {
		cfg.Logger.Warn("cannot find the task of a node event", "node", nodeID, "error", err)
		return
	}
	if !found {
		return
	}
	agentEvent, ok := terminal.DecodeSideLine(event.Payload)
	if !ok {
		return
	}
	cfg.Sink.Handle(ctx, taskID, agentEvent)
}

// sleepFor waits d, or returns the context error when ctx ends first.
func sleepFor(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the loop stops on the context error itself
	case <-timer.C:
		return nil
	}
}

// NodeWorktreeTaskIndex finds the active tasks of the nodes by their worktree folder. The active tasks are read once per
// time to live. A worktree that is not in them is remembered as unknown for the same time to live, so the events of a
// worktree no active task holds do not read the tasks again for each event. A task that starts after its worktree was
// looked up as unknown is found once that answer expires, so it can be missed for at most the time to live.
//
// The tasks are read outside the lock that guards the index, so a lookup of a worktree that is known and fresh is answered
// while another read is in flight. Reads are serialized: a lookup that waited for one reuses it when it is newer than the
// lookup.
type NodeWorktreeTaskIndex struct {
	list func(context.Context) ([]models.Task, error)
	root string
	now  func() time.Time
	ttl  time.Duration
	// loadMu serializes the reads of the active tasks. It is never taken while mu is held.
	loadMu sync.Mutex
	// mu guards the fields below. It is never held while the active tasks are read.
	mu     sync.Mutex
	loaded time.Time
	byKey  map[string]models.TaskID
	// missed holds the worktrees the last reads did not find, with the time of the lookup that found them missing.
	missed map[string]time.Time
}

var _ NodeWorktreeTasks = (*NodeWorktreeTaskIndex)(nil)

// NewNodeWorktreeTasks builds the index over list, which returns the active tasks. root is the worktrees folder the
// worktree folders of the nodes are relative to, and now is the injected clock.
func NewNodeWorktreeTasks(list func(context.Context) ([]models.Task, error), root string, now func() time.Time, ttl time.Duration) *NodeWorktreeTaskIndex {
	return &NodeWorktreeTaskIndex{list: list, root: root, now: now, ttl: ttl, missed: map[string]time.Time{}}
}

// TaskAt returns the active task that runs on nodeID in the worktree folder worktree, if there is one.
func (x *NodeWorktreeTaskIndex) TaskAt(ctx context.Context, nodeID string, worktree string) (models.TaskID, bool, error) {
	key := nodeWorktreeKey(nodeID, worktree)
	asked := x.now()
	x.mu.Lock()
	id, found := x.byKey[key]
	if found && asked.Sub(x.loaded) < x.ttl {
		x.mu.Unlock()
		return id, true, nil
	}
	if at, known := x.missed[key]; known && asked.Sub(at) < x.ttl {
		x.mu.Unlock()
		return models.TaskID{}, false, nil
	}
	x.mu.Unlock()

	if err := x.reload(ctx, asked); err != nil {
		return models.TaskID{}, false, err
	}

	x.mu.Lock()
	defer x.mu.Unlock()
	id, found = x.byKey[key]
	if found {
		delete(x.missed, key)
		return id, true, nil
	}
	x.missed[key] = x.loaded
	return models.TaskID{}, false, nil
}

// reload reads the active tasks, unless a read that finished after asked already did: the index then holds an answer at
// least as recent as the lookup. The read runs without mu, so the lookups of the known worktrees are not held by it.
func (x *NodeWorktreeTaskIndex) reload(ctx context.Context, asked time.Time) error {
	x.loadMu.Lock()
	defer x.loadMu.Unlock()
	x.mu.Lock()
	fresh := x.loaded.After(asked)
	x.mu.Unlock()
	if fresh {
		return nil
	}
	tasks, err := x.list(ctx)
	if err != nil {
		return fmt.Errorf("list the active tasks: %w", err)
	}
	byKey := make(map[string]models.TaskID, len(tasks))
	for _, task := range tasks {
		if task.NodeID == "" || task.WorktreePath == "" {
			continue
		}
		rel, err := filepath.Rel(x.root, task.WorktreePath)
		if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		byKey[nodeWorktreeKey(task.NodeID, filepath.ToSlash(rel))] = task.ID
	}
	loaded := x.now()
	x.mu.Lock()
	defer x.mu.Unlock()
	x.byKey = byKey
	x.loaded = loaded
	for key, at := range x.missed {
		if loaded.Sub(at) >= x.ttl {
			delete(x.missed, key)
		}
	}
	return nil
}

// nodeWorktreeKey identifies a worktree of a node.
func nodeWorktreeKey(nodeID string, worktree string) string {
	return nodeID + "|" + worktree
}
