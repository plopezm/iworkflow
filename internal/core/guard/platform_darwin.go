package guard

import (
	"os/exec"
)

// platformSandboxes lists sandbox-exec when it is on PATH. Whether its profile works is decided by the self-test.
func platformSandboxes() []Sandbox {
	path, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return nil
	}
	seatbelt, err := NewSeatbelt(path)
	if err != nil {
		return nil
	}
	return []Sandbox{seatbelt}
}
