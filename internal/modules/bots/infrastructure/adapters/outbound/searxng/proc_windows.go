package searxng

import (
	"os/exec"

	coreprocess "iworkflow/internal/core/process"
)

// isolate does nothing: Windows has no process group to join here. The watchdog waits on the app and ends the child's tree,
// and kill takes the whole tree from the app's side.
func isolate(*exec.Cmd) {}

func kill(command *exec.Cmd) error {
	return coreprocess.KillTree(uint32(command.Process.Pid)) //nolint:gosec,wrapcheck // a pid is never negative; done confirms the kill
}

// killLeftovers does nothing after the child is reaped: its pid may already belong to another process, so nothing is killed
// by pid here. The watchdog ends the tree it leaves behind before it exits (see watchdog.py).
func killLeftovers(*exec.Cmd) {}
