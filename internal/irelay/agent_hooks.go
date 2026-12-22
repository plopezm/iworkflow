package irelay

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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
// A launch with no hook gets none. The settings file is written under the node cache with the node's own binary, before
// the program starts, because the program reads it at its start; the master sends neither path. The events file is not
// touched here: confirmHook creates it once the program has started, and abandonHook removes the settings when it has not.
// A hook the node does not translate, or one without a program, is refused.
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

// confirmHook creates the events file of a launch whose program started, when the task has none yet. The file is opened for
// append and never truncated: the events the hooks wrote before this launch are still unread by the master's stream, and a
// truncation would cut them. A launch without a hook has no events file.
func (h *TerminalHandler) confirmHook(open relayproto.TerminalOpen) error {
	if open.Hook == "" {
		return nil
	}
	eventsDir, err := h.roots.Resolve(path.Join(cacheDirName, agentEventsDirName))
	if err != nil {
		return mapResolveError(err)
	}
	events := filepath.Join(eventsDir, EventsFileName(path.Clean(open.Path)))
	file, err := os.OpenFile(events, os.O_CREATE|os.O_WRONLY|os.O_APPEND, agentFileMode)
	if err != nil {
		return fmt.Errorf("create the agent events file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close the agent events file: %w", err)
	}
	return nil
}

// abandonHook undoes the hook of a launch whose program did not start: the settings file that hookArgs wrote is removed, so
// the node keeps no settings that nothing uses. A removal that fails is logged, not returned, because the launch is refused
// with the start failure either way.
func (h *TerminalHandler) abandonHook(open relayproto.TerminalOpen) {
	if open.Hook == "" {
		return
	}
	hooksDir, err := h.roots.Resolve(path.Join(cacheDirName, agentHooksDirName, hex.EncodeToString([]byte(path.Clean(open.Path)))))
	if err != nil {
		h.logger.Warn("cannot find the settings of a launch that did not start", "name", open.Name, "err", err.Error())
		return
	}
	if err := os.Remove(filepath.Join(hooksDir, claudeSettingsName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.logger.Warn("cannot remove the settings of a launch that did not start", "name", open.Name, "err", err.Error())
	}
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
