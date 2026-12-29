//go:build unix

package clilogin

import (
	"os/exec"

	"iworkflow/internal/core/process"
)

// setGroup makes the CLI lead its own process group, so a kill ends what the CLI started too. Call it before Start.
func setGroup(cmd *exec.Cmd) {
	process.SetProcessGroup(cmd)
}

// killGroup ends the CLI's group. The caller has started the CLI; a group that is already gone is not an error.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = process.KillGroup(cmd.Process.Pid) // best effort: the group may have exited on its own
	}
}
