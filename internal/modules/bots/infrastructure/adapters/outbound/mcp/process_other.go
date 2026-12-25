//go:build !unix

package mcp

import "os/exec"

// setProcessGroup has no effect here: the platform has no process groups this client can use, so only the server itself is ended.
func setProcessGroup(*exec.Cmd) {}

// killGroup ends the server process.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
