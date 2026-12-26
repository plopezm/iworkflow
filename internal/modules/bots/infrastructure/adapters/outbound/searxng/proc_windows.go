package searxng

import (
	"os/exec"

	coreprocess "iworkflow/internal/core/process"
)

// isolate does nothing: Windows has no process group to join here. The watchdog ends the child when the app's pipe closes,
// and kill takes the whole tree.
func isolate(*exec.Cmd) {}

func kill(command *exec.Cmd) error {
	return coreprocess.KillTree(uint32(command.Process.Pid)) //nolint:gosec,wrapcheck // a pid is never negative; done confirms the kill
}
