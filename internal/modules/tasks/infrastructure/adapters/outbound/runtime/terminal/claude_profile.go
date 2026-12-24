package terminal

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/claude"
)

const (
	settingsFlag           = "--settings"
	effortFlag             = "--effort"
	claudeSettingsFileName = "claude-settings.json"
)

var (
	errNoHookExecutable = errors.New("claude side channel: no executable for the hooks")
	// claudeSubcommands are the commands of the Claude Code CLI (`claude --help`). A first prompt that is exactly one of
	// them runs the command instead of starting the TUI, even after `--`.
	claudeSubcommands = map[string]struct{}{
		"agents": {}, "attach": {}, "auth": {}, "auto-mode": {}, "doctor": {}, "gateway": {}, "help": {},
		"import": {}, "install": {}, "kill": {}, "logs": {}, "mcp": {}, "plugin": {}, "plugins": {}, "purge": {},
		"respawn": {}, "rm": {}, "setup-token": {}, "stop": {}, "ultrareview": {}, "update": {}, "upgrade": {},
	}
)

// claudeHookEvents are the Claude Code hooks the side channel listens to, each with the matcher it needs. The
// translator maps them to the neutral events; SubagentStop is not one of them, since it is not the end of the run.
var claudeHookEvents = []struct {
	event   string
	matcher string
}{
	{event: "UserPromptSubmit"},
	{event: "Stop"},
	{event: "Notification"},
	{event: "PostToolUse"},
	{event: "PermissionDenied"},
}

// claudeProfile launches Claude Code's own TUI. Its lifecycle comes from the hooks of a per-task settings file that
// runs hookExecutable; without one the launch goes with no side channel.
func claudeProfile(binary, hookExecutable string) profile {
	return profile{
		binary:      binary,
		flags:       claudeFlags,
		install:     installClaudeHooks(hookExecutable),
		misread:     isClaudeSubcommand,
		nodeProgram: claudeNodeProgram,
		nodeHook:    claudeNodeHook,
	}
}

const (
	// claudeNodeProgram is Claude Code's name on an irelay node: the node resolves it on its own PATH, so the binary of this
	// PC never reaches the node.
	claudeNodeProgram = "claude"
	// claudeNodeHook is the side channel a node installs for Claude Code.
	claudeNodeHook = "claude"
)

// ClaudeHookEventNames returns the Claude Code hooks the side channel listens to, in their order. An irelay node installs
// the same hooks for its own Claude launches, and a test keeps the two lists equal.
func ClaudeHookEventNames() []string {
	names := make([]string, 0, len(claudeHookEvents))
	for _, hook := range claudeHookEvents {
		names = append(names, hook.event)
	}
	return names
}

// claudeFlags returns the arguments of a Claude launch: `--continue` when resuming, the settings with the hooks,
// `--model` with the model name (the provider has no flag in claude), `--effort` from the thinking level, the related
// project folders as the chat adapter gives them and, when given, the first prompt after `--`.
func claudeFlags(resume bool, channel channelLaunch, options models.LaunchOptions, prompt *string) []string {
	var args []string
	if resume {
		args = append(args, resumeFlag)
	}
	args = append(args, channel.args...)
	if options.Model != nil {
		args = append(args, modelFlag, options.Model.Model)
	}
	if effort := claudeEffort(options.Thinking); effort != "" {
		args = append(args, effortFlag, effort)
	}
	args = append(args, claude.RelatedProjectArgs(options.AddDirs)...)
	return appendPrompt(args, prompt)
}

// claudeEffort maps the thinking level to `--effort`, as the chat adapter does: no level or "off" has no flag, and
// "minimal" (which only pi has) becomes the lowest level Claude has.
func claudeEffort(thinking *string) string {
	if thinking == nil || *thinking == "off" {
		return ""
	}
	if *thinking == "minimal" {
		return "low"
	}
	return *thinking
}

// isClaudeSubcommand reports whether Claude would read a first prompt as one of its commands.
func isClaudeSubcommand(message string) bool {
	_, isCommand := claudeSubcommands[strings.ToLower(strings.TrimSpace(message))]
	return isCommand
}

// installClaudeHooks writes the settings of the task, which hook the lifecycle events to the events file through
// hookExecutable, and returns the flag that loads it.
func installClaudeHooks(hookExecutable string) installer {
	return func(folder, events string) (channelLaunch, error) {
		if hookExecutable == "" {
			return channelLaunch{}, errNoHookExecutable
		}
		body, err := claudeSettings(hookExecutable, events)
		if err != nil {
			return channelLaunch{}, fmt.Errorf("side channel settings: %w", err)
		}
		settings := filepath.Join(folder, claudeSettingsFileName)
		if err := os.WriteFile(settings, body, sideChannelFileMode); err != nil {
			return channelLaunch{}, fmt.Errorf("side channel settings: %w", err)
		}
		return channelLaunch{args: []string{settingsFlag, settings}}, nil
	}
}

// claudeHookCommand is one command hook in the exec form: the executable and its arguments, with no shell.
type claudeHookCommand struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// claudeHookGroup is the hooks of one event, with the matcher that selects when they run.
type claudeHookGroup struct {
	Matcher string              `json:"matcher,omitempty"`
	Hooks   []claudeHookCommand `json:"hooks"`
}

// claudeSettingsFile is the settings file Claude Code loads with --settings.
type claudeSettingsFile struct {
	Hooks map[string][]claudeHookGroup `json:"hooks"`
}

// claudeSettings returns the settings file that runs the hook command for every mapped event.
func claudeSettings(hookExecutable, events string) ([]byte, error) {
	command := claudeHookCommand{Type: "command", Command: hookExecutable, Args: sidechannel.HookArgs(events)}
	hooks := make(map[string][]claudeHookGroup, len(claudeHookEvents))
	for _, hook := range claudeHookEvents {
		hooks[hook.event] = append(hooks[hook.event], claudeHookGroup{Matcher: hook.matcher, Hooks: []claudeHookCommand{command}})
	}
	body, err := json.MarshalIndent(claudeSettingsFile{Hooks: hooks}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal claude settings: %w", err)
	}
	return body, nil
}
