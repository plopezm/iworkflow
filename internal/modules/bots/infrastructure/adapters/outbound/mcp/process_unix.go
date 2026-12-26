//go:build unix

package mcp

import (
	"os/exec"

	"iworkflow/internal/core/process"
)

// setProcessGroup makes the server lead its own process group, so stopping it reaches what it started too. Call it before Start.
func setProcessGroup(cmd *exec.Cmd) {
	process.SetProcessGroup(cmd)
}

// killGroup kills the server's process group. A group that is already gone is not an error: the server ended on its own.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = process.KillGroup(cmd.Process.Pid)
}
