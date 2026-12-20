package irelay

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"iworkflow/internal/core/relayproto"
)

const (
	// agentEventsDirName is the folder under the cache where the hooks of the agents write their events: one JSON line per
	// event, in one file per task worktree (see EventsFileName).
	agentEventsDirName string = "agent-events"
	// agentEventsScanEvery is how often the node reads the events files for new lines.
	agentEventsScanEvery time.Duration = 250 * time.Millisecond
	// agentEventsMaxLine bounds the bytes read per file per scan, and the length of a line still waiting for its newline. A
	// longer one is dropped, so an events file can never grow the node's memory without limit.
	agentEventsMaxLine int = 1 << 20
	// agentEventsSuffix is the extension of an events file.
	agentEventsSuffix string = ".jsonl"
	// AgentEventKind is the kind of the events the node publishes for the lines of an events file.
	AgentEventKind string = "hook"
)

// EventsFileName is the name of the events file of the task worktree at worktree, a workspace-relative forward-slash path.
// The name is the hex of the path, so it is one file name on every OS and the node can tell the worktree from it.
func EventsFileName(worktree string) string {
	return hex.EncodeToString([]byte(worktree)) + agentEventsSuffix
}

// decodeEventsFileName returns the worktree an events file belongs to. A name that is not the name EventsFileName makes is
// not an events file of a task.
func decodeEventsFileName(name string) (string, bool) {
	stem, ok := strings.CutSuffix(name, agentEventsSuffix)
	if !ok || stem == "" {
		return "", false
	}
	raw, err := hex.DecodeString(stem)
	if err != nil || len(raw) == 0 {
		return "", false
	}
	worktree := string(raw)
	if worktree == "." || validateRel(worktree) != nil {
		return "", false
	}
	return worktree, true
}

// AgentEventProducer publishes the lines the agents' hooks append to the events files of the node into the event hub, so
// the master reads them on its event stream (S11). It only reads: a line is published once, when its newline is there, in
// the order it was written. A line that is not a JSON object is skipped, and so is a file that is not a regular file of
// the folder.
//
// Limit: no agent runs on a node yet. The start of a remote task launches its agent on this PC (the agent runtime has no
// node route), and nothing installs the hook of the agent on a node, so nothing writes these files there today. The
// producer, the hook command (irelay side-channel, cmd/irelay) and the master's consumer are wired and tested end to end
// with a line written as the hook writes it; the agent launch on the node and the hook installation are the missing parts.
type AgentEventProducer struct {
	dir    string
	hub    *EventHub
	logger *slog.Logger
	// files is the read position of each events file the producer has seen. A file that is gone is forgotten at the next scan.
	files map[string]*tailState
}

// tailState is how far one events file was read, and the bytes of its line that has no newline yet.
type tailState struct {
	offset  int64
	pending []byte
}

// NewAgentEventProducer returns the producer of the events files in dir, publishing into hub.
func NewAgentEventProducer(dir string, hub *EventHub, logger *slog.Logger) *AgentEventProducer {
	if logger == nil {
		logger = slog.Default()
	}
	return &AgentEventProducer{dir: dir, hub: hub, logger: logger, files: map[string]*tailState{}}
}

// Run scans the events files every interval until ctx ends, then returns nil. The first scan runs at once.
func (p *AgentEventProducer) Run(ctx context.Context, every time.Duration) error {
	if every <= 0 {
		return fmt.Errorf("the scan interval must be positive, got %s", every)
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if err := p.Scan(); err != nil {
			p.logger.Warn("cannot read the agent events", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// Scan reads the new lines of every events file once and publishes them. A folder that does not exist yet has no events.
func (p *AgentEventProducer) Scan() error {
	entries, err := os.ReadDir(p.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list the agent events folder: %w", err)
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		worktree, ok := decodeEventsFileName(entry.Name())
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		seen[entry.Name()] = true
		if err := p.tail(entry.Name(), worktree); err != nil {
			p.logger.Warn("cannot read an agent events file", "worktree", worktree, "error", err)
		}
	}
	for name := range p.files {
		if !seen[name] {
			delete(p.files, name)
		}
	}
	return nil
}

// tail publishes the complete lines written to one events file since the last scan.
func (p *AgentEventProducer) tail(name string, worktree string) error {
	state := p.files[name]
	if state == nil {
		state = &tailState{}
		p.files[name] = state
	}
	file, err := os.Open(filepath.Join(p.dir, name))
	if err != nil {
		return fmt.Errorf("open the events file: %w", err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("inspect the events file: %w", err)
	}
	if info.Size() < state.offset {
		// The file was rewritten shorter: what it holds now is new, read it from its start.
		state.offset = 0
		state.pending = nil
	}
	if _, err := file.Seek(state.offset, io.SeekStart); err != nil {
		return fmt.Errorf("seek the events file: %w", err)
	}
	chunk, err := io.ReadAll(io.LimitReader(file, int64(agentEventsMaxLine)))
	if err != nil {
		return fmt.Errorf("read the events file: %w", err)
	}
	state.offset += int64(len(chunk))
	state.pending = append(state.pending, chunk...)
	for {
		end := bytes.IndexByte(state.pending, '\n')
		if end < 0 {
			break
		}
		line := bytes.TrimSuffix(state.pending[:end], []byte("\r"))
		if isEventObject(line) {
			p.hub.Publish(relayproto.Event{Kind: AgentEventKind, Task: worktree, Payload: json.RawMessage(append([]byte(nil), line...))})
		}
		state.pending = state.pending[end+1:]
	}
	if len(state.pending) > agentEventsMaxLine {
		state.pending = nil
	}
	return nil
}

// isEventObject reports whether line is one JSON object, the only shape an agent event has.
func isEventObject(line []byte) bool {
	trimmed := bytes.TrimSpace(line)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
