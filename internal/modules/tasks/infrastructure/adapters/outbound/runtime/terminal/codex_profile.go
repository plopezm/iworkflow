package terminal

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// codexResumeSubcommand and codexResumeLastFlag continue the most recent session of the folder: `codex resume --last`
	// (the picker is off, and the sessions are the ones of the working folder).
	codexResumeSubcommand = "resume"
	codexResumeLastFlag   = "--last"
	codexModelFlag        = "--model"
	codexConfigFlag       = "--config"
	codexAddDirFlag       = "--add-dir"
	// codexEffortKey is the config key of the reasoning effort. The CLI takes no --effort on its TUI; the key is accepted
	// by the config parser (verified with codex-cli 0.180.0), and the catalog lists the values the models accept.
	codexEffortKey = "model_reasoning_effort"
	// codexNodeProgram is Codex's name on an irelay node: the node resolves it on its own PATH, so the binary of this PC
	// never reaches it.
	codexNodeProgram = "codex"
	// codexNodeHook is the side channel an irelay node installs for codex: the node writes the hooks into the codex home of
	// the node and sets the events file of the launch in its environment (relayproto.TerminalHookCodex).
	codexNodeHook = "codex"
)

// codexSubcommands are the commands of the Codex CLI (`codex --help`). A first prompt that is exactly one of them would run
// the command instead of starting the TUI, so it is delivered with a leading space.
var codexSubcommands = map[string]struct{}{
	"agents": {}, "exec": {}, "review": {}, "login": {}, "logout": {}, "mcp": {}, "plugin": {}, "app-server": {},
	"remote-control": {}, "completion": {}, "update": {}, "doctor": {}, "sandbox": {}, "debug": {}, "resume": {},
	"queue": {}, "archive": {}, "delete": {}, "migrate-rollouts": {}, "migrate-nfs-db": {}, "unarchive": {}, "fork": {},
	"exec-server": {}, "features": {}, "help": {}, "e": {},
}

// codexProfile launches the Codex TUI. Its lifecycle comes from the hooks codex runs once the user approves them in its own
// review: hookExecutable is the binary those hooks run. Empty means the launches carry no side channel.
func codexProfile(binary, hookExecutable string) profile {
	return profile{
		binary:      binary,
		flags:       codexFlags,
		install:     installCodexHooks(hookExecutable),
		misread:     isCodexSubcommand,
		nodeProgram: codexNodeProgram,
		nodeHook:    codexNodeHook,
	}
}

// installCodexHooks makes sure the codex config of the user carries the iworkflow hook block, which runs hookExecutable for
// each status event, and gives the launch the events file of the task in the environment. The block only adds events: when
// it cannot be written the launch goes on without them, and codex keeps the hooks it has not been asked to trust.
func installCodexHooks(hookExecutable string) installer {
	return func(_, events string) (channelLaunch, error) {
		if !sidechannel.CodexStatusHooksEnabled(os.Getenv) {
			// Opted out (IWF_CODEX_STATUS_HOOKS=off): the launch has no status events, and the block a former launch wrote is
			// removed, so codex runs none of its hooks.
			if _, err := sidechannel.RemoveCodexHooks(sidechannel.CodexHome(os.Getenv)); err != nil {
				slog.Warn("codex status hooks could not be removed after the opt-out", "error", err)
			}
			return channelLaunch{}, nil
		}
		if hookExecutable == "" {
			return channelLaunch{}, errNoHookExecutable
		}
		if _, err := sidechannel.InstallCodexHooks(sidechannel.CodexHome(os.Getenv), hookExecutable); err != nil {
			slog.Warn("codex status hooks not installed; the task runs without status events", "error", err)
			return channelLaunch{}, fmt.Errorf("codex side channel: %w", err)
		}
		return channelLaunch{env: []outbound.InteractiveEnvVar{{Key: sideChannelEnv, Value: events}}}, nil
	}
}

// codexFlags returns the arguments of a Codex launch: `resume --last` when resuming, the model, the effort as a config key,
// one `--add-dir` per related project and, when given, the first prompt after `--`, so that a prompt is never read as a flag.
func codexFlags(resume bool, _ channelLaunch, options models.LaunchOptions, prompt *string) []string {
	var args []string
	if resume {
		args = append(args, codexResumeSubcommand, codexResumeLastFlag)
	}
	if options.Model != nil {
		args = append(args, codexModelFlag, options.Model.Model)
	}
	if options.Thinking != nil {
		args = append(args, codexConfigFlag, codexEffortKey+"="+*options.Thinking)
	}
	for _, dir := range options.AddDirs {
		args = append(args, codexAddDirFlag, dir)
	}
	return appendPrompt(args, prompt)
}

// isCodexSubcommand reports whether Codex would read a first prompt as one of its commands.
func isCodexSubcommand(message string) bool {
	_, isCommand := codexSubcommands[strings.ToLower(strings.TrimSpace(message))]
	return isCommand
}
