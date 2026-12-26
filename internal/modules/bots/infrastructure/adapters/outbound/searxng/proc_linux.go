package searxng

import (
	"os/exec"

	coreprocess "iworkflow/internal/core/process"
)

// isolate gives the child its own process group. It does not set the Linux parent-death signal: that kills only the direct
// child, so the group's grandchildren would outlive the app. The watchdog ends the whole group when the app dies.
func isolate(command *exec.Cmd) {
	coreprocess.SetProcessGroup(command)
}

func kill(command *exec.Cmd) error {
	return coreprocess.KillGroup(command.Process.Pid) //nolint:wrapcheck // The caller only tries to kill; done confirms it.
}
