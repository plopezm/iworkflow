package irelay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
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
	// piExtensionPrefix and piExtensionSuffix name the pi extension file of one launch, which pi loads with -e. Each launch
	// gets a name of its own, as the settings do, so a launch never rewrites the extension another launch still loads.
	piExtensionPrefix string = "pi-side-channel-"
	piExtensionSuffix string = ".mjs"
	// claudeSettingsFlag is the flag that loads the settings file, and extensionFlag the one that loads the pi extension.
	claudeSettingsFlag string      = "--settings"
	extensionFlag      string      = "-e"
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

// launchHook is what one hook kind gives a launch: the arguments that load the hook, which go before the program's own, the
// environment the hook needs (KEY=VALUE, added to the node's own), and the files the hook wrote, which the launch removes
// when it ends.
type launchHook struct {
	args  []string
	env   []string
	files []string
}

// hookInstall writes the files of one hook kind for a launch of a task: events is the events file the hook appends to, and
// dir the folder under the node cache where the task's hook files are written.
type hookInstall func(h *TerminalHandler, events string, dir string) (launchHook, error)

// hookInstaller returns the installer of a hook kind the node translates, and false for any other name. The master sends
// only the name: the node maps it to code it owns, so no path, environment or content comes from the wire.
func hookInstaller(kind string) (hookInstall, bool) {
	switch kind {
	case relayproto.TerminalHookClaude:
		return installClaudeHook, true
	case relayproto.TerminalHookPi:
		return installPiHook, true
	case relayproto.TerminalHookCodex:
		return installCodexHook, true
	default:
		return nil, false
	}
}

// hookArgs installs the hook a launch names and returns what the launch adds to its program (see launchHook). A launch with
// no hook adds nothing. The hook files are written under the node cache with the node's own binary or the extension it
// embeds, before the program starts, because the program reads them at its start; each has a name of its own (see
// writeHookFile). The master sends neither path. The events file is not touched here: confirmHook creates it once the
// program has started. A hook the node does not translate, or one without a program, is refused.
func (h *TerminalHandler) hookArgs(open relayproto.TerminalOpen) (launchHook, error) {
	if open.Hook == "" {
		return launchHook{}, nil
	}
	install, ok := hookInstaller(open.Hook)
	if !ok {
		return launchHook{}, newAPIError(400, relayproto.CodeInvalidRequest, "this node does not install the hook %q", open.Hook)
	}
	if open.Name == "" {
		return launchHook{}, newAPIError(400, relayproto.CodeInvalidRequest, "a hook needs the program it belongs to")
	}
	rel := path.Clean(open.Path)
	eventsDir, err := h.roots.Resolve(path.Join(cacheDirName, agentEventsDirName))
	if err != nil {
		return launchHook{}, mapResolveError(err)
	}
	if err := os.MkdirAll(eventsDir, agentDirMode); err != nil {
		return launchHook{}, fmt.Errorf("create the agent events folder: %w", err)
	}
	events := filepath.Join(eventsDir, EventsFileName(rel))
	hooksDir, err := h.roots.Resolve(path.Join(cacheDirName, agentHooksDirName, hex.EncodeToString([]byte(rel))))
	if err != nil {
		return launchHook{}, mapResolveError(err)
	}
	if err := os.MkdirAll(hooksDir, agentDirMode); err != nil {
		return launchHook{}, fmt.Errorf("create the agent hooks folder: %w", err)
	}
	return install(h, events, hooksDir)
}

// installClaudeHook writes the settings file of a Claude launch, whose hooks run the node's own binary with the events file.
func installClaudeHook(h *TerminalHandler, events string, dir string) (launchHook, error) {
	exe, err := os.Executable()
	if err != nil {
		return launchHook{}, fmt.Errorf("find the node binary for the hooks: %w", err)
	}
	body, err := claudeSettings(exe, events)
	if err != nil {
		return launchHook{}, err
	}
	settings, err := h.writeHookFile(dir, claudeSettingsPrefix, claudeSettingsSuffix, body)
	if err != nil {
		return launchHook{}, err
	}
	return launchHook{args: []string{claudeSettingsFlag, settings}, files: []string{settings}}, nil
}

// installPiHook writes the pi extension the node embeds and gives pi and gentle-shell the environment of the side channel:
// the events file the extension appends to, and the gentle-shell host flag for its dialogs.
func installPiHook(h *TerminalHandler, events string, dir string) (launchHook, error) {
	extension, err := h.writeHookFile(dir, piExtensionPrefix, piExtensionSuffix, sidechannel.PiExtension())
	if err != nil {
		return launchHook{}, err
	}
	return launchHook{
		args:  []string{extensionFlag, extension},
		env:   []string{sidechannel.PiEventsEnv + "=" + events, sidechannel.InteractiveHostEnv + "=1"},
		files: []string{extension},
	}, nil
}

// installCodexHook writes the codex hook block into the codex config of the node's codex home, which runs the node's own
// binary for each status event, and gives the launch the events file of its task in the environment. Codex runs the hooks
// once the user approves them in its review. A block the node cannot write leaves the launch without events: the hooks only
// add them, so the launch goes on.
func installCodexHook(h *TerminalHandler, events string, _ string) (launchHook, error) {
	if !sidechannel.CodexStatusHooksEnabled(os.Getenv) {
		// Opted out on this node (IWF_CODEX_STATUS_HOOKS=off): the launch has no status events, and the block a former launch
		// wrote is removed, so codex runs none of its hooks.
		if _, err := sidechannel.RemoveCodexHooks(sidechannel.CodexHome(os.Getenv)); err != nil {
			h.logger.Warn("codex status hooks could not be removed after the opt-out", "err", err.Error())
		}
		return launchHook{}, nil
	}
	exe, err := os.Executable()
	if err == nil {
		_, err = sidechannel.InstallCodexHooks(sidechannel.CodexHome(os.Getenv), exe)
	}
	if err != nil {
		h.logger.Warn("codex status hooks not installed on the node; the task runs without status events", "err", err.Error())
		return launchHook{}, nil
	}
	return launchHook{env: []string{sidechannel.PiEventsEnv + "=" + events}}, nil
}

// writeHookFile writes one hook file of a launch into dir, under a name no other launch has, and registers the file as the
// file of a running launch. Before it writes, it sweeps the node's stray hook files (see sweepHookSettings), at most once per
// hookSweepInterval. The file is created exclusively, so a name is never reused over another launch's file.
func (h *TerminalHandler) writeHookFile(dir string, prefix string, suffix string, body []byte) (string, error) {
	h.hooks.mu.Lock()
	defer h.hooks.mu.Unlock()
	if now := time.Now(); now.Sub(h.hooks.lastSweep) >= hookSweepInterval {
		h.hooks.lastSweep = now
		h.sweepHookSettings(filepath.Dir(dir))
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("name the agent hook file: %w", err)
	}
	file := filepath.Join(dir, prefix+hex.EncodeToString(nonce[:])+suffix)
	handle, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, agentFileMode)
	if err != nil {
		return "", fmt.Errorf("create the agent hook file: %w", err)
	}
	_, writeErr := handle.Write(body)
	if err := errors.Join(writeErr, handle.Close()); err != nil {
		_ = os.Remove(file) //nolint:errcheck // the launch is refused with the write failure; this file is its own
		return "", fmt.Errorf("write the agent hook file: %w", err)
	}
	if h.hooks.paths == nil {
		h.hooks.paths = map[string]struct{}{}
	}
	h.hooks.paths[file] = struct{}{}
	return file, nil
}

// sweepHookSettings removes the hook files of the node's launches that are not running and were written more than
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
			if !isHookFileName(file.Name()) || !file.Type().IsRegular() {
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

// isHookFileName reports whether name is the name of a launch's hook file: a Claude settings file, the legacy single one,
// or a pi extension.
func isHookFileName(name string) bool {
	if name == claudeSettingsLegacyName {
		return true
	}
	return (strings.HasPrefix(name, claudeSettingsPrefix) && strings.HasSuffix(name, claudeSettingsSuffix)) ||
		(strings.HasPrefix(name, piExtensionPrefix) && strings.HasSuffix(name, piExtensionSuffix))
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

// releaseHook removes the hook files of a launch that has ended and stops counting them as live. The program of the launch has
// exited by then, so nothing reads the files again. The launch removes only its own files, never another launch's. A removal
// that fails is logged, not returned, because the launch has already answered.
func (h *TerminalHandler) releaseHook(name string, files []string) {
	for _, file := range files {
		h.hooks.mu.Lock()
		delete(h.hooks.paths, file)
		h.hooks.mu.Unlock()
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			h.logger.Warn("cannot remove the hook files of a launch that ended", "name", name, "err", err.Error())
		}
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
