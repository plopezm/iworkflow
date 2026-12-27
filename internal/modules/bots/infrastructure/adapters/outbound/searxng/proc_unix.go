//go:build unix && !linux

package searxng

import (
	"os/exec"

	coreprocess "iworkflow/internal/core/process"
)

// isolate gives the child its own process group.
func isolate(command *exec.Cmd) {
	coreprocess.SetProcessGroup(command)
}

func kill(command *exec.Cmd) error {
	return coreprocess.KillGroup(command.Process.Pid) //nolint:wrapcheck // The caller only tries to kill; done confirms it.
}
