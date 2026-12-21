//go:build !unix

package api

import (
	"fmt"
	"os/exec"
)

// startInGroup has no process group to set up on this platform: the CLI is killed alone.
func startInGroup(_ *exec.Cmd) {}

// killGroup kills the CLI process. What it started is not reached on this platform.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := cmd.Process.Kill(); err != nil {
		return fmt.Errorf("kill claude CLI: %w", err)
	}
	return nil
}
