//go:build unix

package guard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"iworkflow/internal/core/process"
)

// runTree is the process tree of one command: its group, everything it started, and what escaped them.
type runTree = *process.Tree

// setProcessGroup makes the command the leader of a new process group, so the whole tree can be killed at once.
func setProcessGroup(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// watchTree starts recording the tree of the command led by pid. Call it right after the command starts.
func watchTree(ctx context.Context, pid int) runTree {
	return process.Watch(ctx, pid)
}

// killTree ends the tree of a command. pipes are the command's output pipes: a process that escaped the group but still
// holds one of them is killed too.
func killTree(ctx context.Context, tree runTree, pipes ...*os.File) error {
	if err := tree.Kill(ctx, pipes...); err != nil {
		return fmt.Errorf("kill the command's processes: %w", err)
	}
	return nil
}

// fdDirs lists, in order of preference, the directories that name the open descriptors of this process.
var fdDirs []string = []string{"/proc/self/fd", "/dev/fd"}

// sealInheritedFDs marks every descriptor above 2 close-on-exec. Go opens its own files that way, but a launcher or
// a plugin may have left others inheritable, and the child would otherwise start with them: an open file outside the
// bot's directory is a way around the confinement. The descriptors the child needs are set up by os/exec after this.
func sealInheritedFDs() error {
	for _, dir := range fdDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			fd, err := strconv.Atoi(entry.Name())
			if err != nil || fd <= 2 {
				continue
			}
			// A descriptor that closed meanwhile, such as the one ReadDir itself used, makes this a no-op.
			syscall.CloseOnExec(fd)
		}
		return nil
	}
	return errors.New("no directory of open descriptors could be read")
}
