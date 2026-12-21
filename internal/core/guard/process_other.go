//go:build !unix

package guard

import (
	"errors"
	"os/exec"
)

// errNoProcessGroups reports that this platform cannot kill a command's whole process tree. Runs are refused rather
// than left without that guarantee.
var errNoProcessGroups error = errors.New("process groups are unavailable on this platform; commands cannot run safely")

// setProcessGroup always fails here, so no command starts without process-tree cleanup.
func setProcessGroup(_ *exec.Cmd) error {
	return errNoProcessGroups
}

// killGroup has nothing to kill here: setProcessGroup never lets a command start.
func killGroup(_ int) error {
	return nil
}

// sealInheritedFDs does nothing here: no command starts on this platform.
func sealInheritedFDs() {}
