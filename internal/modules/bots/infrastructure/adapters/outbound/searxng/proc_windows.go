package searxng

import (
	"os/exec"

	coreprocess "iworkflow/internal/core/process"
)

// isolate does nothing: the managed instance is not installed on Windows.
func isolate(*exec.Cmd) {}

func kill(command *exec.Cmd) error {
	return coreprocess.KillTree(uint32(command.Process.Pid)) //nolint:gosec,wrapcheck // a pid is never negative; done confirms the kill
}
