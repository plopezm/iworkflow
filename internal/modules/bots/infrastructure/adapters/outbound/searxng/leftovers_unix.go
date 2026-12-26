//go:build unix

package searxng

import "os/exec"

// killLeftovers ends what the instance left in its process group once the instance has exited. Kill is a no-op when none
// are left.
func killLeftovers(command *exec.Cmd) {
	_ = kill(command)
}
