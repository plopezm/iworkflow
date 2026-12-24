//go:build !unix

package guard

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

// errNoProcessGroups reports that this platform cannot kill a command's whole process tree. Runs are refused rather
// than left without that guarantee.
var errNoProcessGroups error = errors.New("process groups are unavailable on this platform; commands cannot run safely")

// runTree has nothing to record here: setProcessGroup never lets a command start.
type runTree struct{}

// setProcessGroup always fails here, so no command starts without process-tree cleanup.
func setProcessGroup(_ *exec.Cmd) error {
	return errNoProcessGroups
}

// watchTree records nothing on this platform: no command starts without a process group.
func watchTree(_ context.Context, _ int) runTree {
	return runTree{}
}

// killTree has nothing to kill here: setProcessGroup never lets a command start.
func killTree(_ context.Context, _ runTree, _ ...*os.File) error {
	return nil
}

// sealInheritedFDs does nothing here: no command starts on this platform.
func sealInheritedFDs() error { return nil }
