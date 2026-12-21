package tools

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// ScriptPolicy judges the paths a script skill names against the bot's directory. Every argument is confined with
// guard.Confine, which resolves symbolic links and ".." the way the kernel does, so a link that leaves the directory is
// refused as well as a plain path. A "--name=value" argument is judged both as written and by its value.
//
// The policy covers what the command names. It does not confine what the program does with a file it opens by a name
// the policy never saw; the OS sandbox, or the user's grant for the exact command, covers that.
//
// Known limits. They are documented and pinned by tests; they are not changed by this code:
//   - A grant covers the exact command line, not the content of the script file it names. Changing that file keeps the
//     grant, because the grant is for the argv.
//   - An interpreter (sh, bash, python3, node) can run arbitrary code given arguments. The code text of an argument, such
//     as "sh -c <text>", is not judged as a path: it is accepted. Only the OS sandbox, or the user's grant on the visible
//     argv, contains it.
//
// ScriptPolicy implements outbound.ScriptPaths. It holds no state.
type ScriptPolicy struct{}

// Check fails with ErrSkillPath when an element of command (argv[0] when it is a path, and every argument) names a
// location outside root. A bare argv[0] is not judged here: the domain allows only the interpreters of its allowlist.
func (ScriptPolicy) Check(root string, command []string) error {
	if len(command) == 0 {
		return fmt.Errorf("%w: the command is empty", berrors.ErrInvalidSkill)
	}
	if strings.Contains(command[0], "/") {
		if err := confineArgument(root, command[0]); err != nil {
			return err
		}
	}
	for _, arg := range command[1:] {
		if err := confineArgument(root, arg); err != nil {
			return err
		}
		if value, ok := flagValue(arg); ok {
			if err := confineArgument(root, value); err != nil {
				return err
			}
		}
	}
	return nil
}

// Resolve returns the argv a script runs with, judged again at run time: argv[0] becomes the real absolute path of the
// script inside root, or the absolute path of the interpreter found on the PATH for a bare name. The arguments are
// passed as they were written; the process starts in the bot's directory, where they are judged.
func (p ScriptPolicy) Resolve(root string, command []string) ([]string, error) {
	if err := p.Check(root, command); err != nil {
		return nil, err
	}
	argv := append([]string(nil), command...)
	if strings.Contains(command[0], "/") {
		real, err := guard.Confine(root, command[0])
		if err != nil {
			return nil, fmt.Errorf("resolve script %q: %w", command[0], err)
		}
		argv[0] = real
		return argv, nil
	}
	found, err := exec.LookPath(command[0])
	if err != nil {
		return nil, fmt.Errorf("find interpreter %q on the PATH: %w", command[0], err)
	}
	if !filepath.IsAbs(found) {
		return nil, fmt.Errorf("interpreter %q resolved to a relative path", command[0])
	}
	argv[0] = found
	return argv, nil
}

// confineArgument judges one argument as a path. An empty argument names nothing.
func confineArgument(root string, arg string) error {
	if arg == "" {
		return nil
	}
	if _, err := guard.Confine(root, arg); err != nil {
		if errors.Is(err, guard.ErrOutsideRoot) {
			return fmt.Errorf("%w: %q leaves the bot's directory", berrors.ErrSkillPath, arg)
		}
		return fmt.Errorf("judge %q: %w", arg, err)
	}
	return nil
}

// flagValue returns the value of a "-x=value" or "--name=value" argument.
func flagValue(arg string) (string, bool) {
	if !strings.HasPrefix(arg, "-") {
		return "", false
	}
	i := strings.IndexByte(arg, '=')
	if i < 0 {
		return "", false
	}
	return arg[i+1:], true
}
