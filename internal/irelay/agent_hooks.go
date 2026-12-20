package irelay

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/sidechannel"
)

const (
	// agentHooksDirName is the folder under the cache where the node writes the settings of the agent hooks, one folder per
	// task worktree.
	agentHooksDirName string = "agent-hooks"
	// claudeSettingsName is the settings file Claude Code loads with --settings.
	claudeSettingsName string = "claude-settings.json"
	// claudeSettingsFlag is the flag that loads the settings file.
	claudeSettingsFlag string      = "--settings"
	agentDirMode       os.FileMode = 0o700
	agentFileMode      os.FileMode = 0o600
)

// claudeHookEvents are the Claude Code hooks the node installs: the ones the master's side channel translates. A parity
// test keeps this list equal to the master's.
var claudeHookEvents = []string{"UserPromptSubmit", "Stop", "Notification", "PostToolUse", "PermissionDenied"}

// ClaudeHookEventNames returns the Claude Code hooks a node installs, in their order.
func ClaudeHookEventNames() []string {
	return append([]string(nil), claudeHookEvents...)
}

// claudeHookCommand is one command hook in the exec form, which runs the node's own binary with no shell.
type claudeHookCommand struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// claudeHookGroup is the hooks of one event.
type claudeHookGroup struct {
	Hooks []claudeHookCommand `json:"hooks"`
}

// claudeSettingsFile is the settings file Claude Code loads with --settings.
type claudeSettingsFile struct {
	Hooks map[string][]claudeHookGroup `json:"hooks"`
}

// hookArgs installs the hook a launch names and returns the arguments that load it, to be put before the program's own.
// A launch with no hook gets none. The events file of the task is created empty, so a launch starts from nothing, and the
// settings file is written under the node cache with the node's own binary: the master sends neither path. A hook the node
// does not translate, or one without a program, is refused.
func (h *TerminalHandler) hookArgs(open relayproto.TerminalOpen) ([]string, error) {
	switch open.Hook {
	case "":
		return nil, nil
	case relayproto.TerminalHookClaude:
		if open.Name == "" {
			return nil, newAPIError(400, relayproto.CodeInvalidRequest, "a hook needs the program it belongs to")
		}
	default:
		return nil, newAPIError(400, relayproto.CodeInvalidRequest, "this node does not install the hook %q", open.Hook)
	}
	rel := path.Clean(open.Path)
	eventsDir, err := h.roots.Resolve(path.Join(cacheDirName, agentEventsDirName))
	if err != nil {
		return nil, mapResolveError(err)
	}
	if err := os.MkdirAll(eventsDir, agentDirMode); err != nil {
		return nil, fmt.Errorf("create the agent events folder: %w", err)
	}
	events := filepath.Join(eventsDir, EventsFileName(rel))
	if err := os.WriteFile(events, nil, agentFileMode); err != nil {
		return nil, fmt.Errorf("create the agent events file: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find the node binary for the hooks: %w", err)
	}
	body, err := claudeSettings(exe, events)
	if err != nil {
		return nil, err
	}
	hooksDir, err := h.roots.Resolve(path.Join(cacheDirName, agentHooksDirName, hex.EncodeToString([]byte(rel))))
	if err != nil {
		return nil, mapResolveError(err)
	}
	if err := os.MkdirAll(hooksDir, agentDirMode); err != nil {
		return nil, fmt.Errorf("create the agent hooks folder: %w", err)
	}
	settings := filepath.Join(hooksDir, claudeSettingsName)
	if err := os.WriteFile(settings, body, agentFileMode); err != nil {
		return nil, fmt.Errorf("write the agent hook settings: %w", err)
	}
	return []string{claudeSettingsFlag, settings}, nil
}

// claudeSettings returns the settings that run the hook command, with the node's binary, for every event.
func claudeSettings(exe, events string) ([]byte, error) {
	command := claudeHookCommand{Type: "command", Command: exe, Args: sidechannel.HookArgs(events)}
	hooks := make(map[string][]claudeHookGroup, len(claudeHookEvents))
	for _, event := range claudeHookEvents {
		hooks[event] = []claudeHookGroup{{Hooks: []claudeHookCommand{command}}}
	}
	body, err := json.MarshalIndent(claudeSettingsFile{Hooks: hooks}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode the agent hook settings: %w", err)
	}
	return body, nil
}

// programAvailable reports whether the program resolves on this node, with the search the node uses to start it.
func programAvailable(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
