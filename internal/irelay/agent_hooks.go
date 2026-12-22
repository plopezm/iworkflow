package irelay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/sidechannel"
)

const (
	// agentHooksDirName is the folder under the cache where the node writes the settings of the agent hooks, one folder per
	// task worktree.
	agentHooksDirName string = "agent-hooks"
	// claudeSettingsPrefix and claudeSettingsSuffix name the settings file of one launch, which Claude Code loads with --settings.
	// Each launch gets a name of its own, so a launch never overwrites or removes the settings another launch of the same task
	// still uses.
	claudeSettingsPrefix string = "claude-settings-"
	claudeSettingsSuffix string = ".json"
	// claudeSettingsLegacyName is the single settings file a node wrote before each launch had its own. The sweep removes it too.
	claudeSettingsLegacyName string = "claude-settings.json"
	// hookSettingsRetention is how long the settings of a launch that is not running are kept before the sweep removes them.
	// A launch removes its own settings when it ends, so only a node that stopped during a launch leaves some behind.
	hookSettingsRetention time.Duration = 24 * time.Hour
	// hookSweepInterval is the least time between two sweeps. The sweep reads every task folder under the lock every launch
	// takes, so it must not run on each launch.
	hookSweepInterval time.Duration = time.Hour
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

// hookFiles are the settings files of the launches running on this node. The sweep never removes one of them, whatever its
// age, and the lock guards the set and the sweep together with the writes.
type hookFiles struct {
	mu    sync.Mutex
	paths map[string]struct{}
	// lastSweep is when the sweep last ran, so it runs at most once per hookSweepInterval.
	lastSweep time.Time
}

// resetSweepThrottle makes the next launch sweep. The caller does not hold mu.
func (f *hookFiles) resetSweepThrottle() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSweep = time.Time{}
}

// hookArgs installs the hook a launch names and returns the arguments that load it, to be put before the program's own, and
// the settings file those arguments load. A launch with no hook gets none. The settings file is written under the node cache
// with the node's own binary, before the program starts, because the program reads it at its start; it has a name of its own
// (see writeSettings). The master sends neither path. The events file is not touched here: confirmHook creates it once the
// program has started. A hook the node does not translate, or one without a program, is refused.
func (h *TerminalHandler) hookArgs(open relayproto.TerminalOpen) ([]string, string, error) {
	switch open.Hook {
	case "":
		return nil, "", nil
	case relayproto.TerminalHookClaude:
		if open.Name == "" {
			return nil, "", newAPIError(400, relayproto.CodeInvalidRequest, "a hook needs the program it belongs to")
		}
	default:
		return nil, "", newAPIError(400, relayproto.CodeInvalidRequest, "this node does not install the hook %q", open.Hook)
	}
	rel := path.Clean(open.Path)
	eventsDir, err := h.roots.Resolve(path.Join(cacheDirName, agentEventsDirName))
	if err != nil {
		return nil, "", mapResolveError(err)
	}
	if err := os.MkdirAll(eventsDir, agentDirMode); err != nil {
		return nil, "", fmt.Errorf("create the agent events folder: %w", err)
	}
	events := filepath.Join(eventsDir, EventsFileName(rel))
	exe, err := os.Executable()
	if err != nil {
		return nil, "", fmt.Errorf("find the node binary for the hooks: %w", err)
	}
	body, err := claudeSettings(exe, events)
	if err != nil {
		return nil, "", err
	}
	hooksDir, err := h.roots.Resolve(path.Join(cacheDirName, agentHooksDirName, hex.EncodeToString([]byte(rel))))
	if err != nil {
		return nil, "", mapResolveError(err)
	}
	if err := os.MkdirAll(hooksDir, agentDirMode); err != nil {
		return nil, "", fmt.Errorf("create the agent hooks folder: %w", err)
	}
	settings, err := h.writeSettings(hooksDir, body)
	if err != nil {
		return nil, "", err
	}
	return []string{claudeSettingsFlag, settings}, settings, nil
}

// writeSettings writes the settings of one launch into dir, under a name no other launch has, and registers the file as the
// settings of a running launch. Before it writes, it sweeps the node's stray settings (see sweepHookSettings), at most once per hookSweepInterval. The file is
// created exclusively, so a name is never reused over another launch's settings.
func (h *TerminalHandler) writeSettings(dir string, body []byte) (string, error) {
	h.hooks.mu.Lock()
	defer h.hooks.mu.Unlock()
	if now := time.Now(); now.Sub(h.hooks.lastSweep) >= hookSweepInterval {
		h.hooks.lastSweep = now
		h.sweepHookSettings(filepath.Dir(dir))
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("name the agent hook settings: %w", err)
	}
	settings := filepath.Join(dir, claudeSettingsPrefix+hex.EncodeToString(nonce[:])+claudeSettingsSuffix)
	file, err := os.OpenFile(settings, os.O_WRONLY|os.O_CREATE|os.O_EXCL, agentFileMode)
	if err != nil {
		return "", fmt.Errorf("create the agent hook settings: %w", err)
	}
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(settings) //nolint:errcheck // the launch is refused with the write failure; this file is its own
		return "", fmt.Errorf("write the agent hook settings: %w", err)
	}
	if h.hooks.paths == nil {
		h.hooks.paths = map[string]struct{}{}
	}
	h.hooks.paths[settings] = struct{}{}
	return settings, nil
}

// sweepHookSettings removes the settings files of the node's launches that are not running and were written more than
// hookSettingsRetention ago, in every task folder under root. A running launch's file is never removed. The caller holds
// h.hooks.mu.
func (h *TerminalHandler) sweepHookSettings(root string) {
	tasks, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			h.logger.Warn("cannot list the agent hook settings", "err", err.Error())
		}
		return
	}
	cutoff := time.Now().Add(-hookSettingsRetention)
	for _, task := range tasks {
		if !task.IsDir() {
			continue
		}
		dir := filepath.Join(root, task.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			h.logger.Warn("cannot list the agent hook settings of a task", "err", err.Error())
			continue
		}
		for _, file := range files {
			if !isHookSettingsName(file.Name()) || !file.Type().IsRegular() {
				continue
			}
			settings := filepath.Join(dir, file.Name())
			if _, running := h.hooks.paths[settings]; running {
				continue
			}
			info, err := file.Info()
			if err != nil || info.ModTime().After(cutoff) {
				continue
			}
			if err := os.Remove(settings); err != nil && !errors.Is(err, fs.ErrNotExist) {
				h.logger.Warn("cannot remove a stray agent hook settings file", "err", err.Error())
			}
		}
	}
}

// isHookSettingsName reports whether name is the name of a launch's settings file, or the legacy single one.
func isHookSettingsName(name string) bool {
	return name == claudeSettingsLegacyName || (strings.HasPrefix(name, claudeSettingsPrefix) && strings.HasSuffix(name, claudeSettingsSuffix))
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

// releaseHook removes the settings of a launch that has ended and stops counting them as live. The program of the launch has
// exited by then, so nothing reads the file again. The launch removes only its own file, never another launch's. A removal
// that fails is logged, not returned, because the launch has already answered.
func (h *TerminalHandler) releaseHook(name string, settings string) {
	if settings == "" {
		return
	}
	h.hooks.mu.Lock()
	delete(h.hooks.paths, settings)
	h.hooks.mu.Unlock()
	if err := os.Remove(settings); err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.logger.Warn("cannot remove the settings of a launch that ended", "name", name, "err", err.Error())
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
