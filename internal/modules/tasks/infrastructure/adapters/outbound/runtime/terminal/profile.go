package terminal

import (
	"strings"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// channelLaunch is what a program is given to report its lifecycle: the flags that load its side channel and the
// environment that names it. The zero value is a launch without a side channel.
type channelLaunch struct {
	args []string
	env  []outbound.InteractiveEnvVar
}

// installer writes the files a program reads to report its lifecycle into the private folder of a task, and returns
// what the launch must pass it. events is the file the program appends its events to.
type installer func(folder, events string) (channelLaunch, error)

// flagsBuilder returns the arguments that follow the program name in one launch. channel is what the side channel
// contributed (empty without one); prompt is the first message, when the launch carries one.
type flagsBuilder func(resume bool, channel channelLaunch, options models.LaunchOptions, prompt *string) []string

// profile is how one agent program is launched in its terminal session.
type profile struct {
	binary string
	// env is the environment of every launch of the program, before its side channel adds its own.
	env []outbound.InteractiveEnvVar
	// flags builds the arguments of a launch.
	flags flagsBuilder
	// install writes the program's side channel. Nil means the program reports nothing.
	install installer
	// misread reports whether the program would take the first prompt for something else than a message (a command
	// of its own). Nil means no prompt is. A leading `@` is always guarded: see guardPrompt.
	misread func(message string) bool
	// nodeProgram is the name the program has on an irelay node, where the node resolves it with its own search, and
	// nodeHook the side channel the node installs for it. Empty means the program cannot run on a node.
	nodeProgram string
	nodeHook    string
}

// piNodeHook is the side channel an irelay node installs for pi and for gentle-shell: the node writes the extension and sets
// the events variable itself (relayproto.TerminalHookPi).
const piNodeHook = "pi"

// piProfile launches pi, or gentle-shell, which shares its CLI. nodeProgram is the name the program has on an irelay node,
// or "" when it cannot run there.
func piProfile(binary string, nodeProgram string) profile {
	return profile{
		binary:      binary,
		env:         []outbound.InteractiveEnvVar{{Key: interactiveHostEnv, Value: "1"}},
		flags:       piFlags,
		install:     installPiExtension,
		nodeProgram: nodeProgram,
		nodeHook:    piNodeHook,
	}
}

// piFlags returns the arguments of a pi launch: the resume flag, the side channel, the provider and model, the
// thinking level and, when given, the first prompt. The prompt comes after `--`, so one that starts with `-` is never
// read as a flag.
func piFlags(resume bool, channel channelLaunch, options models.LaunchOptions, prompt *string) []string {
	var args []string
	if resume {
		args = append(args, resumeFlag)
	}
	args = append(args, channel.args...)
	if options.Model != nil {
		args = append(args, providerFlag, options.Model.Provider, modelFlag, options.Model.Model)
	}
	if options.Thinking != nil {
		args = append(args, thinkingFlag, *options.Thinking)
	}
	return appendPrompt(args, prompt)
}

// appendPrompt adds the first prompt after `--`, when there is one.
func appendPrompt(args []string, prompt *string) []string {
	if prompt == nil {
		return args
	}
	return append(args, endOfOptions, *prompt)
}

// guardPrompt returns the first prompt as the program must receive it. A prompt that starts with `@` would be read as
// a file, and one that equals a command of the program would run the command; one leading space makes either an
// ordinary message (verified with pi and claude), and the model reads the same text.
func (p profile) guardPrompt(message string) string {
	if strings.HasPrefix(message, "@") || (p.misread != nil && p.misread(message)) {
		return " " + message
	}
	return message
}
