//go:build unix

package api

import (
	"fmt"
	"os/exec"

	"iworkflow/internal/core/process"
)

// startInGroup makes the CLI lead its own process group, so a call that is cancelled or times out kills what the CLI
// started too. Call it before Start.
func startInGroup(cmd *exec.Cmd) {
	process.SetProcessGroup(cmd)
}

// killGroup kills the CLI's process group. The CLI leads the group, so its pid is the group id. It is called from
// cmd.Cancel only, while the call is live. Known residual: Wait may reap the CLI just before a late cancel, and then the
// pid could be reused; the same window exists in the other process runners of this repository.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := process.KillGroup(cmd.Process.Pid); err != nil {
		return fmt.Errorf("kill claude CLI group: %w", err)
	}
	return nil
}
