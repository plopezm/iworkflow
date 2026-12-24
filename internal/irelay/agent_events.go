package irelay

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	// agentEventsRetention is how long an events file is kept after its last write. A file that has not changed for longer
	// belongs to a task that ended, so the node removes it and stops reading it.
	agentEventsRetention time.Duration = 7 * 24 * time.Hour
	// agentEventsWarnEvery is the least time between two warnings about the same file or folder, so a failure that persists
	// is logged once per interval rather than on every scan.
	agentEventsWarnEvery time.Duration = 10 * time.Second
	// agentEventsHeadBytes is how many leading bytes identify the content of an events file. A file whose head changed was
	// rewritten, even when its size and its identity did not change.
	agentEventsHeadBytes int64 = 64
	// folderWarnKey is the warning key of the events folder itself, as opposed to the key of one events file.
	folderWarnKey string = "folder"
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
// The events files that exist when the producer starts are read from their end, because an earlier run published their
// lines already; a file that appears later is read from its first line. A file that is replaced, shortened or rewritten is
// read from its start again. A file no write has touched for agentEventsRetention is removed. A failure that persists is
// logged once per agentEventsWarnEvery and file, never on every scan.
//
// The Claude Code agents run on the node in their terminal UI, and their hooks append to these files: the node installs
// the hook settings of a launch (agent_hooks.go), and the hook command is this binary's side-channel subcommand (cmd/irelay).
type AgentEventProducer struct {
	dir    string
	hub    *EventHub
	logger *slog.Logger
	// files is the read state of each events file the producer has seen. A file that is gone is forgotten at the next scan.
	files map[string]*tailState
	// warned is when each warning key was last logged: a file name, or the key of the folder.
	warned map[string]time.Time
	// now is the clock the retention and the warning interval are measured with.
	now func() time.Time
}

// tailState is how far one events file was read, the bytes of its line that has no newline yet, and the identity of the
// file the offset belongs to.
type tailState struct {
	offset  int64
	pending []byte
	// info is the file the offset was read from, and head the digest of its first headLen bytes at that time. A different
	// file, a shorter one, or one whose head changed was rewritten, so it is read from its start.
	info    fs.FileInfo
	headLen int64
	head    [sha256.Size]byte
}

// NewAgentEventProducer returns the producer of the events files in dir, publishing into hub. The files that exist now are
// read from their end, so a producer that starts over an earlier run does not publish that run's lines again.
func NewAgentEventProducer(dir string, hub *EventHub, logger *slog.Logger) *AgentEventProducer {
	if logger == nil {
		logger = slog.Default()
	}
	p := &AgentEventProducer{dir: dir, hub: hub, logger: logger, files: map[string]*tailState{}, warned: map[string]time.Time{}, now: time.Now}
	p.adoptExisting()
	return p
}

// adoptExisting records the events files that exist when the producer starts, read up to their current end. A folder that
// cannot be listed has no files to adopt; the first scan reports it.
func (p *AgentEventProducer) adoptExisting() {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if _, ok := decodeEventsFileName(entry.Name()); !ok || !entry.Type().IsRegular() {
			continue
		}
		state, err := stateAtEnd(filepath.Join(p.dir, entry.Name()))
		if err == nil {
			p.files[entry.Name()] = state
		}
	}
}

// stateAtEnd returns the read state of the events file at path, positioned at its end.
func stateAtEnd(path string) (*tailState, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open the events file: %w", err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect the events file: %w", err)
	}
	state := &tailState{offset: info.Size()}
	if err := state.remember(file, info); err != nil {
		return nil, err
	}
	return state, nil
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
			p.warn(folderWarnKey, "cannot read the agent events", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// Scan reads the new lines of every events file once and publishes them. A folder that does not exist yet has no events.
// An events file no write has touched for agentEventsRetention is removed instead of read.
//
// The state of a file that is gone is forgotten at the end of the scan: its read offset, and its warning key, which is kept
// only while the file is listed. A file that was pruned or never opened has no state to keep either way.
func (p *AgentEventProducer) Scan() error {
	entries, err := os.ReadDir(p.dir)
	if errors.Is(err, fs.ErrNotExist) {
		entries = nil
	} else if err != nil {
		return fmt.Errorf("list the agent events folder: %w", err)
	}
	listed := make(map[string]bool, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		worktree, ok := decodeEventsFileName(entry.Name())
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		listed[entry.Name()] = true
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			p.warn(entry.Name(), "cannot inspect an agent events file", "worktree", worktree, "error", err)
			continue
		}
		if p.now().Sub(info.ModTime()) > agentEventsRetention {
			p.prune(entry.Name(), worktree)
			continue
		}
		seen[entry.Name()] = true
		if err := p.tail(entry.Name(), worktree); err != nil {
			p.warn(entry.Name(), "cannot read an agent events file", "worktree", worktree, "error", err)
		}
	}
	for name := range p.files {
		if !seen[name] {
			delete(p.files, name)
		}
	}
	for key := range p.warned {
		if key != folderWarnKey && !listed[key] {
			delete(p.warned, key)
		}
	}
	return nil
}

// prune removes the events file of a task that ended long ago. A hook that writes to it again creates it, and the producer
// then reads that new file from its first line.
func (p *AgentEventProducer) prune(name string, worktree string) {
	delete(p.files, name)
	delete(p.warned, name)
	if err := os.Remove(filepath.Join(p.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.warn(name, "cannot remove an old agent events file", "worktree", worktree, "error", err)
	}
}

// warn logs msg unless the same key was logged less than agentEventsWarnEvery ago, so a failure that persists is reported
// once per interval.
func (p *AgentEventProducer) warn(key string, msg string, args ...any) {
	now := p.now()
	if last, ok := p.warned[key]; ok && now.Sub(last) < agentEventsWarnEvery {
		return
	}
	p.warned[key] = now
	p.logger.Warn(msg, args...)
}

// tail publishes the complete lines written to one events file since the last scan.
func (p *AgentEventProducer) tail(name string, worktree string) error {
	file, err := os.Open(filepath.Join(p.dir, name))
	if err != nil {
		return fmt.Errorf("open the events file: %w", err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("inspect the events file: %w", err)
	}
	state := p.files[name]
	if state == nil {
		state = &tailState{}
		p.files[name] = state
	}
	if state.rewritten(file, info) {
		// The file was replaced or rewritten: what it holds now is new, read it from its start.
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
	return state.remember(file, info)
}

// rewritten reports whether the file is no longer the one the offset was read from: another file of the same name, a
// shorter one, or one whose first bytes changed. A file that has not been read yet is not rewritten.
func (s *tailState) rewritten(file *os.File, info fs.FileInfo) bool {
	if s.info == nil {
		return false
	}
	if !os.SameFile(s.info, info) || info.Size() < s.offset {
		return true
	}
	head, err := headDigest(file, s.headLen)
	return err != nil || head != s.head
}

// remember records the identity of the file and the digest of its head as of the size info reports.
func (s *tailState) remember(file *os.File, info fs.FileInfo) error {
	n := min(info.Size(), agentEventsHeadBytes)
	head, err := headDigest(file, n)
	if err != nil {
		return err
	}
	s.info = info
	s.headLen = n
	s.head = head
	return nil
}

// headDigest returns the digest of the first n bytes of file. A file shorter than n was truncated since it was measured.
func headDigest(file *os.File, n int64) ([sha256.Size]byte, error) {
	buf := make([]byte, n)
	read, err := file.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return [sha256.Size]byte{}, fmt.Errorf("read the head of the events file: %w", err)
	}
	if int64(read) < n {
		return [sha256.Size]byte{}, fmt.Errorf("the events file is shorter than its head: %w", io.ErrUnexpectedEOF)
	}
	return sha256.Sum256(buf), nil
}

// isEventObject reports whether line is one JSON object, the only shape an agent event has.
func isEventObject(line []byte) bool {
	trimmed := bytes.TrimSpace(line)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
