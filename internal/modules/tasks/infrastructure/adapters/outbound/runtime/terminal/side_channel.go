package terminal

import (
	"bytes"
	"context"
	_ "embed" // the pi extension ships inside the binary
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	sideChannelEnv       = "IWF_SIDE_CHANNEL"
	extensionFlag        = "-e"
	extensionFileName    = "pi_side_channel.mjs"
	eventsFileName       = "events.jsonl"
	sideChannelDirMode   = 0o700
	sideChannelFileMode  = 0o600
	sideChannelPollEvery = 150 * time.Millisecond
	// maxLineBytes bounds one pending line: a longer one is dropped instead of growing without limit.
	maxLineBytes = 1 << 20
)

//go:embed pi_side_channel.mjs
var piExtension []byte

// sideChannel is where a program reports its lifecycle: one private folder per task under dir.
type sideChannel struct {
	dir string
}

// folder is the private folder of the task.
func (s sideChannel) folder(taskID models.TaskID) string {
	return filepath.Join(s.dir, taskID.String())
}

// prepare creates the private folder of the task with an empty events file, lets install write the program's own
// files into it, and returns what the launch passes the program with the path of the events file. A previous
// launch of the task leaves nothing behind: the events file starts empty. When install fails the folder is removed.
func (s sideChannel) prepare(taskID models.TaskID, install installer) (channelLaunch, string, error) {
	folder := s.folder(taskID)
	if err := os.MkdirAll(folder, sideChannelDirMode); err != nil {
		return channelLaunch{}, "", fmt.Errorf("side channel folder: %w", err)
	}
	events := filepath.Join(folder, eventsFileName)
	if err := os.WriteFile(events, nil, sideChannelFileMode); err != nil {
		return channelLaunch{}, "", fmt.Errorf("side channel events file: %w", err)
	}
	launch, err := install(folder, events)
	if err != nil {
		_ = os.RemoveAll(folder) // best effort: nothing in the folder is read once the launch goes without the channel
		return channelLaunch{}, "", err
	}
	return launch, events, nil
}

// installPiExtension writes the pi extension into the folder. pi loads it with -e and appends to the events file
// named by IWF_SIDE_CHANNEL.
func installPiExtension(folder, events string) (channelLaunch, error) {
	extension := filepath.Join(folder, extensionFileName)
	if err := os.WriteFile(extension, piExtension, sideChannelFileMode); err != nil {
		return channelLaunch{}, fmt.Errorf("side channel extension: %w", err)
	}
	return channelLaunch{
		args: []string{extensionFlag, extension},
		env:  []outbound.InteractiveEnvVar{{Key: sideChannelEnv, Value: events}},
	}, nil
}

// sideLine is one line of the events file.
type sideLine struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Active counts the background jobs and subagents running while the agent is settled.
	Active uint32 `json:"active"`
}

// decodeLine maps one line of the events file to the event it reports. A line that is not JSON or names an
// unknown event is skipped: the file is written by a program the application does not control.
func decodeLine(line []byte) (models.AgentEvent, bool) {
	var parsed sideLine
	if err := json.Unmarshal(line, &parsed); err != nil {
		return nil, false
	}
	switch parsed.Type {
	case "agent_start":
		return models.RunStarted{}, true
	case "agent_settled":
		return models.RunSettled{}, true
	case "dialog_start":
		if parsed.ID == "" {
			return nil, false
		}
		return models.DialogRequested{Request: models.DialogRequest{ID: parsed.ID, Title: parsed.Title, Kind: dialogKind(parsed.Kind)}}, true
	case "dialog_end":
		if parsed.ID == "" {
			return nil, false
		}
		return models.DialogResolved{DialogID: parsed.ID}, true
	case "activity":
		return models.SubagentsChanged{Active: parsed.Active}, true
	case "notice":
		if parsed.Title == "" {
			return nil, false
		}
		return models.Notice{Level: noticeLevel(parsed.Kind), Message: parsed.Title}, true
	default:
		return nil, false
	}
}

// DecodeSideLine maps one line of a side-channel events file to the agent event it reports. The hook events of an irelay
// node are the same lines, so the master decodes them the way it decodes the events of a local agent.
func DecodeSideLine(line []byte) (models.AgentEvent, bool) {
	return decodeLine(line)
}

// noticeLevel maps the level a program names; an unknown one is information.
func noticeLevel(kind string) models.NoticeLevel {
	switch kind {
	case "warning":
		return models.NoticeWarning
	case "error":
		return models.NoticeError
	default:
		return models.NoticeInfo
	}
}

// dialogKind maps the kind of a pi prompt. A custom prompt has no closer shape than a free input.
func dialogKind(kind string) models.DialogKind {
	switch kind {
	case "select":
		return models.SelectDialog{}
	case "confirm":
		return models.ConfirmDialog{}
	case "editor":
		return models.EditorDialog{}
	default:
		return models.InputDialog{}
	}
}

// tailer follows an events file and delivers what it reports until stopped.
type tailer struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// startTail follows the file from its start. The goroutine belongs to the tailer: stop ends it, after a last
// read of what the program wrote before it ended.
func startTail(path string, deliver func(models.AgentEvent)) *tailer {
	ctx, cancel := context.WithCancel(context.Background())
	t := &tailer{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(t.done)
		t.run(ctx, path, deliver)
	}()
	return t
}

func (t *tailer) run(ctx context.Context, path string, deliver func(models.AgentEvent)) {
	var offset int64
	var pending []byte
	ticker := time.NewTicker(sideChannelPollEvery)
	defer ticker.Stop()
	for {
		stopped := ctx.Err() != nil
		offset, pending = readNew(path, offset, pending, deliver)
		if stopped {
			return
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

// readNew delivers the complete lines written after offset and returns the new offset and the unfinished line.
func readNew(path string, offset int64, pending []byte, deliver func(models.AgentEvent)) (int64, []byte) {
	file, err := os.Open(path) //nolint:gosec // the path is built by prepare under the private folder of the task
	if err != nil {
		return offset, pending
	}
	defer file.Close() //nolint:errcheck // read-only handle
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return offset, pending
	}
	chunk, err := io.ReadAll(io.LimitReader(file, maxLineBytes))
	if err != nil || len(chunk) == 0 {
		return offset, pending
	}
	offset += int64(len(chunk))
	pending = append(pending, chunk...)
	for {
		end := bytes.IndexByte(pending, '\n')
		if end < 0 {
			break
		}
		if event, ok := decodeLine(pending[:end]); ok {
			deliver(event)
		}
		pending = pending[end+1:]
	}
	if len(pending) > maxLineBytes {
		pending = nil
	}
	return offset, pending
}

// stop ends the tailer and waits for its last delivery. It is safe to call more than once.
func (t *tailer) stop() {
	t.once.Do(t.cancel)
	<-t.done
}
