//go:build !unix

package clilogin

import "os/exec"

// setGroup has no process group to set on this platform: the kill below reaches the CLI itself.
func setGroup(_ *exec.Cmd) {}

// killGroup kills the CLI process. Without process groups, what the CLI started may outlive it.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill() // best effort: the process may have exited on its own
	}
}
