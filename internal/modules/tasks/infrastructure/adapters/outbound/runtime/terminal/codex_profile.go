package terminal

import (
	"strings"

	"iworkflow/internal/modules/tasks/domain/models"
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
)

// codexSubcommands are the commands of the Codex CLI (`codex --help`). A first prompt that is exactly one of them would run
// the command instead of starting the TUI, so it is delivered with a leading space.
var codexSubcommands = map[string]struct{}{
	"agents": {}, "exec": {}, "review": {}, "login": {}, "logout": {}, "mcp": {}, "plugin": {}, "app-server": {},
	"remote-control": {}, "completion": {}, "update": {}, "doctor": {}, "sandbox": {}, "debug": {}, "resume": {},
	"queue": {}, "archive": {}, "delete": {}, "migrate-rollouts": {}, "migrate-nfs-db": {}, "unarchive": {}, "fork": {},
	"exec-server": {}, "features": {}, "help": {}, "e": {},
}

// codexProfile launches the Codex TUI. Codex reports no lifecycle here, so the launch carries no side channel and no hook.
func codexProfile(binary string) profile {
	return profile{
		binary:      binary,
		flags:       codexFlags,
		misread:     isCodexSubcommand,
		nodeProgram: codexNodeProgram,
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
