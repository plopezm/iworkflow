//go:build unix

package guard

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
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

// fdDirs lists, in order of preference, the directories that name the open descriptors of this process.
var fdDirs []string = []string{"/proc/self/fd", "/dev/fd"}

// sealInheritedFDs marks every descriptor above 2 close-on-exec. Go opens its own files that way, but a launcher or
// a plugin may have left others inheritable, and the child would otherwise start with them: an open file outside the
// bot's directory is a way around the confinement. The descriptors the child needs are set up by os/exec after this.
func sealInheritedFDs() {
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
		return
	}
}
