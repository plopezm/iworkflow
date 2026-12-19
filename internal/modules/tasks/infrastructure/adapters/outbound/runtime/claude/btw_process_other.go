//go:build !unix

package claude

import (
	"fmt"
	"os/exec"
)

// startForkGroup has no process group to set up on this platform.
func startForkGroup(_ *exec.Cmd) {}

// killForkGroup kills the fork alone: there is no process group to reach what it started.
func killForkGroup(cmd *exec.Cmd) error {
	if err := cmd.Process.Kill(); err != nil {
		return fmt.Errorf("kill fork %d: %w", cmd.Process.Pid, err)
	}
	return nil
}

// platformForkWait is how a fork is waited for here: the fork is reaped first, its stderr has a pipe of its own, and its
// pipes share one btwWaitDelay from the reap.
func platformForkWait() forkWait {
	return forkWait{probe: probeForkExit, ownStderr: true, delay: btwWaitDelay}
}

// probeForkExit reports false: there is no exit probe on this platform, so the fork is reaped first.
func probeForkExit(_ int) bool {
	return false
}
