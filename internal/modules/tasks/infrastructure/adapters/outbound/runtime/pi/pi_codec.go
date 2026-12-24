package pi

import (
	"slices"
	"sync"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime"
)

// subagentStore keeps the last known snapshot of the subagents of each task. A snapshot outlives the agent
// process; only a new start of the task discards it. Access is by task id only, so no iteration order matters.
type subagentStore struct {
	mu        sync.Mutex
	snapshots map[models.TaskID][]models.SubagentTask
}

func newSubagentStore() *subagentStore {
	return &subagentStore{snapshots: make(map[models.TaskID][]models.SubagentTask)}
}

func (s *subagentStore) set(taskID models.TaskID, tasks []models.SubagentTask) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshots[taskID] = tasks
}

func (s *subagentStore) remove(taskID models.TaskID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.snapshots, taskID)
}

func (s *subagentStore) get(taskID models.TaskID) []models.SubagentTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.snapshots[taskID])
}

// sessionStateRequestID correlates the get_state request sent at start. One process sends it once, so a fixed id is unique.
const sessionStateRequestID = "session-state"

// piCodec is the protocol of one pi process: it decodes its stdout, encodes the commands and keeps the
// subagent snapshot and the activity counters of the task. ProcessRuntime serializes its calls, so it needs
// no locking of its own. Its only handshake is the get_state request at start, which reports the session file.
type piCodec struct {
	runtime.NoHandshake
	subagents *subagentStore
	activity  activityTracker
}

var _ runtime.LineCodec = (*piCodec)(nil)

func newPiCodec(subagents *subagentStore) *piCodec {
	return &piCodec{subagents: subagents}
}

// Start asks for the session of the agent: its reply reports the session file, which a btw question forks.
func (c *piCodec) Start() []string {
	return []string{`{"id":"` + sessionStateRequestID + `","type":"get_state"}`}
}

// Decode records the subagent snapshot the line carries, before the events are returned, so a consumer
// that reacts to SubagentsChanged already finds the snapshot. The events get the activity counters folded in.
func (c *piCodec) Decode(taskID models.TaskID, line string) []models.AgentEvent {
	if tasks, ok := decodeSubagentTasks(line); ok {
		c.subagents.set(taskID, tasks)
	}
	return c.activity.fold(decode(line))
}

// Encode returns the stdin record of a command, without its line ending.
func (c *piCodec) Encode(command models.AgentCommand, requestID string) (string, bool, error) {
	return encodeCommand(command, requestID)
}
