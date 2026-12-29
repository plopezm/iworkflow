//go:build unix

package codex

import (
	"log/slog"
	"os/exec"

	"iworkflow/internal/core/process"
)

// setForkGroup makes the fork lead its own process group, so the group can be killed as a whole.
func setForkGroup(cmd *exec.Cmd) {
	process.SetProcessGroup(cmd)
}

// killForkGroup kills the fork and what it started. It is only sent while the fork is not reaped, so the group id cannot
// name another group.
func killForkGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := process.KillGroup(cmd.Process.Pid); err != nil {
		slog.Debug("no se pudo matar el grupo del fork de /btw", "error", err)
	}
}
