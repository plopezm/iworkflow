//go:build linux

package claude

import (
	"errors"

	"golang.org/x/sys/unix"
)

// platformForkWait is how a fork is waited for on Linux: its exit is observed before it is reaped.
func platformForkWait() forkWait {
	return forkWait{probe: probeForkExit, delay: btwWaitDelay}
}

// probeForkExit blocks until the fork exits, and reports true. WNOWAIT observes the exit without reaping the fork: it
// stays a zombie, so its pid and group id stay reserved until Wait, and its group can still be signalled. A probe that
// fails reports false, and the caller then reaps first.
func probeForkExit(pid int) bool {
	for {
		var info unix.Siginfo
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err == nil
	}
}
