//go:build !unix

package codex

import (
	"log/slog"
	"os/exec"
)

// setForkGroup has no process group on this platform: the fork is killed alone.
func setForkGroup(_ *exec.Cmd) {}

// killForkGroup kills the fork process.
func killForkGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := cmd.Process.Kill(); err != nil {
		slog.Debug("no se pudo matar el fork de /btw", "error", err)
	}
}
