package searxng

import (
	"os/exec"
	"syscall"

	coreprocess "iworkflow/internal/core/process"
)

// isolate gives the child its own process group, and has the kernel kill it if the app dies without stopping it.
func isolate(command *exec.Cmd) {
	coreprocess.SetProcessGroup(command)
	command.SysProcAttr.Pdeathsig = syscall.SIGKILL
}

func kill(command *exec.Cmd) error {
	return coreprocess.KillGroup(command.Process.Pid) //nolint:wrapcheck // The caller only tries to kill; done confirms it.
}
