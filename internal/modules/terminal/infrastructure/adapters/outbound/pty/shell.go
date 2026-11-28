// Package pty implements the terminal PtyPort over creack/pty, with an in-memory registry of the
// live sessions. Every session is a login shell in its own session and process group.
package pty

import (
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"

	"iworkflow/internal/core/env"
	outbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// termValue is the TERM that the shell advertises to the programs it runs.
const termValue string = "xterm-256color"

// shellCommand builds the interactive shell with a clean environment: only the system session
// variables survive, PATH is reset to the base path on POSIX, and the shell itself rebuilds the rest
// from its profiles (/etc/profile, ~/.profile, config.fish...) instead of inheriting it.
func shellCommand(flavor env.ShellFlavor, shell string, cwd string, vars []env.Var) *exec.Cmd {
	// The shell outlives the request that opened it, so no request context is attached: the registry stops it.
	cmd := exec.Command(shell, flavor.InteractiveArgs()...) //nolint:noctx // the registry, not a context, owns the shell's lifetime
	cmd.Dir = cwd
	entries := env.SessionEnvFor(flavor, vars)
	if base, ok := flavor.BasePath(); ok {
		entries = append(entries, env.Var{Key: "PATH", Value: base})
	}
	entries = append(entries, env.Var{Key: "TERM", Value: termValue})
	cmd.Env = env.Strings(entries)
	return cmd
}

// parentVars returns the environment of this process as variables, in the order the OS gives them.
func parentVars() []env.Var {
	entries := os.Environ()
	vars := make([]env.Var, 0, len(entries))
	for _, entry := range entries {
		key, value, _ := strings.Cut(entry, "=")
		vars = append(vars, env.Var{Key: key, Value: value})
	}
	return vars
}

// commandFor builds the launch of argv[0] with the rest of argv through the user's login shell, the way the
// tasks runtime launches agents. The program's PATH therefore resolves as it does in a terminal. The session
// environment is the login environment with extra on top, and TERM is set last so it always wins.
func commandFor(argv []string, extra []outbound.EnvVar, cwd string, properties []string) *exec.Cmd {
	invocation := env.LoginShellInvocation(argv[0], argv[1:], parentVars())
	overrides := make([]env.Var, 0, len(extra)+1)
	for _, entry := range extra {
		overrides = append(overrides, env.Var{Key: entry.Key, Value: entry.Value})
	}
	overrides = append(overrides, env.Var{Key: "TERM", Value: termValue})
	// The process outlives the request that starts it. The registry owns its lifetime, so no context.
	name, args := scopedLaunch(properties, systemdRunAvailable(), invocation.Shell, invocation.Args)
	cmd := exec.Command(name, args...) //nolint:noctx // lifetime is owned by the registry, not by a request
	cmd.Dir = cwd
	cmd.Env = env.Strings(mergeEnv(invocation.Env, overrides))
	return cmd
}

// mergeEnv applies overrides on top of base: a base entry whose key is overridden is dropped, and the
// overrides come last, so they win.
func mergeEnv(base, overrides []env.Var) []env.Var {
	overridden := make(map[string]struct{}, len(overrides))
	for _, entry := range overrides {
		overridden[entry.Key] = struct{}{}
	}
	merged := make([]env.Var, 0, len(base)+len(overrides))
	for _, entry := range base {
		if _, replaced := overridden[entry.Key]; !replaced {
			merged = append(merged, entry)
		}
	}
	return append(merged, overrides...)
}

const systemdRunProgram = "systemd-run"

// scopedLaunch returns the program and arguments to run: the shell as is, or the shell inside
// `systemd-run --user --scope` with the properties when there are any and systemd is available.
func scopedLaunch(properties []string, available bool, shell string, shellArgs []string) (string, []string) {
	if !available || len(properties) == 0 {
		return shell, shellArgs
	}
	args := []string{"--user", "--scope", "--quiet"}
	for _, property := range properties {
		args = append(args, "-p", property)
	}
	args = append(args, "--", shell)
	return systemdRunProgram, append(args, shellArgs...)
}

// systemdRunAvailable reports whether systemd-run is on PATH of a Linux host. Cgroups exist only there.
func systemdRunAvailable() bool {
	if goruntime.GOOS != "linux" {
		return false
	}
	_, err := exec.LookPath(systemdRunProgram)
	return err == nil
}
