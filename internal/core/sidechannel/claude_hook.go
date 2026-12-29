// Package sidechannel translates the hooks of an agent program into the neutral events the application follows.
// It is shared by the hidden hook command of the binary and by the terminal runtime, and must not import the
// modules: it only knows the shape of the events file, one JSON line per event.
package sidechannel

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	// Command is the hidden subcommand of the binary that Claude Code runs for each hook.
	Command = "side-channel"
	// ClaudeTarget names the program the hook belongs to.
	ClaudeTarget = "claude"
	// EventsFlag names the events file the hook appends to.
	EventsFlag = "--events"
	// PermissionDialogID is the id of the dialog a Claude permission prompt opens.
	PermissionDialogID = "claude-permission"

	dialogMarkerName = "claude-dialog.open"
	maxPayloadBytes  = 1 << 20
	eventsMode       = 0o600
)

// Event is one line of the events file. The shape is the one the terminal runtime decodes.
type Event struct {
	Type  string `json:"type"`
	ID    string `json:"id,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Title string `json:"title,omitempty"`
}

// hookPayload is the part of a Claude Code hook input the translation reads.
type hookPayload struct {
	HookEventName    string `json:"hook_event_name"`
	Message          string `json:"message"`
	NotificationType string `json:"notification_type"`
}

// HookArgs returns the arguments of the hook command that append to events: the hidden subcommand of the binary,
// so the hook has no shell quoting and works the same on Windows.
func HookArgs(events string) []string {
	return []string{Command, ClaudeTarget, EventsFlag, events}
}

// Translate maps one Claude Code hook input to the events it reports, in the order they happened. A prompt or a
// stop first closes a permission dialog, so the dialog_end is listed even when no dialog is open; RunHook decides
// whether it is written. Input that is not JSON, or a hook the translator does not map, reports nothing.
func Translate(payload []byte) []Event {
	var hook hookPayload
	if err := json.Unmarshal(payload, &hook); err != nil {
		return nil
	}
	closeDialog := Event{Type: "dialog_end", ID: PermissionDialogID}
	switch hook.HookEventName {
	case "UserPromptSubmit":
		return []Event{closeDialog, {Type: "agent_start"}}
	case "Stop":
		return []Event{closeDialog, {Type: "agent_settled"}}
	case "PostToolUse", "PermissionDenied":
		return []Event{closeDialog}
	case "Notification":
		if hook.NotificationType != "permission_prompt" {
			// Any other notification (idle, authentication...) is information for the user, not a question.
			if hook.Message == "" {
				return nil
			}
			return []Event{{Type: "notice", Kind: "info", Title: hook.Message}}
		}
		return []Event{{Type: "dialog_start", ID: PermissionDialogID, Kind: "confirm", Title: hook.Message}}
	default:
		return nil
	}
}

// RunHook reads one Claude Code hook input from stdin and appends the events it translates to the events file.
// A dialog_end is written only while a permission dialog is open: a marker file beside the events records it, so
// the events file gets no dialog_end after every tool call.
func RunHook(stdin io.Reader, events string) error {
	payload, err := io.ReadAll(io.LimitReader(stdin, maxPayloadBytes))
	if err != nil {
		return fmt.Errorf("read hook input: %w", err)
	}
	return appendEvents(Translate(payload), events)
}

// appendEvents appends the events in order to the events file. A dialog_end is written only while a permission dialog is
// open (see RunHook), so it is shared by every program whose hooks translate to these events.
func appendEvents(list []Event, events string) error {
	marker := filepath.Join(filepath.Dir(events), dialogMarkerName)
	for _, event := range list {
		switch event.Type {
		case "dialog_start":
			if err := os.WriteFile(marker, nil, eventsMode); err != nil {
				return fmt.Errorf("open dialog marker: %w", err)
			}
		case "dialog_end":
			if err := os.Remove(marker); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue // no dialog is open: nothing to close
				}
				return fmt.Errorf("close dialog marker: %w", err)
			}
		}
		if err := appendEvent(events, event); err != nil {
			return fmt.Errorf("append event: %w", err)
		}
	}
	return nil
}

// appendEvent appends one event as one JSON line.
func appendEvent(path string, event Event) error {
	line, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, eventsMode) //nolint:gosec // the path is the events file the application created for the task
	if err != nil {
		return fmt.Errorf("open events file: %w", err)
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		_ = file.Close()
		return fmt.Errorf("write events file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close events file: %w", err)
	}
	return nil
}
