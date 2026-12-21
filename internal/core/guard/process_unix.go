//go:build unix

package guard

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
)

// setProcessGroup makes the command the leader of a new process group, so the whole tree can be killed at once.
func setProcessGroup(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// killGroup sends SIGKILL to every process in the group led by pid. A group that no longer exists is not an error.
func killGroup(pid int) error {
	if pid <= 1 {
		// kill(-0) and kill(-1) address far more than one group; refuse them.
		return fmt.Errorf("refuse to kill process group %d", pid)
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("kill process group %d: %w", pid, err)
	}
	return nil
}
