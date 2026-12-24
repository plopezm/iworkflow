package guard

import (
	"os/exec"
)

// platformSandboxes lists bubblewrap when bwrap is on PATH. Whether it actually works is decided by its self-test.
func platformSandboxes() []Sandbox {
	path, err := exec.LookPath("bwrap")
	if err != nil {
		return nil
	}
	bwrap, err := NewBubblewrap(path)
	if err != nil {
		return nil
	}
	return []Sandbox{bwrap}
}
