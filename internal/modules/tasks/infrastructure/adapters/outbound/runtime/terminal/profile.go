package terminal

import (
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
	// refuse rejects a first prompt the program would misread. Nil refuses nothing.
	refuse func(message string) error
}

// piProfile launches pi, or gentle-shell, which shares its CLI.
func piProfile(binary string) profile {
	return profile{
		binary:  binary,
		env:     []outbound.InteractiveEnvVar{{Key: interactiveHostEnv, Value: "1"}},
		flags:   piFlags,
		install: installPiExtension,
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
