//go:build unix

package claude

import (
	"fmt"
	"os/exec"

	"iworkflow/internal/core/process"
)

// startForkGroup makes the fork lead its own process group, so cancelling it kills what it started too. Call it
// before Start.
func startForkGroup(cmd *exec.Cmd) {
	process.SetProcessGroup(cmd)
}

// killForkGroup kills the group of the fork. The fork leads the group, so its pid is the group id, and the kill
// reaches the fork as well. The pid stays reserved until the fork is waited for.
func killForkGroup(cmd *exec.Cmd) error {
	if err := process.KillGroup(cmd.Process.Pid); err != nil {
		return fmt.Errorf("kill fork group %d: %w", cmd.Process.Pid, err)
	}
	return nil
}
