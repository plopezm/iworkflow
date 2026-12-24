//go:build !unix

package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// callTree holds the CLI process on this platform: no process tree is followed here.
type callTree struct {
	cmd *exec.Cmd
}

// startInGroup has no process group to set up on this platform: the CLI is killed alone.
func startInGroup(_ *exec.Cmd) {}

// watchCall keeps the started CLI so killCall can reach it. Nothing else is tracked on this platform.
func watchCall(_ context.Context, cmd *exec.Cmd) callTree {
	return callTree{cmd: cmd}
}

// killCall kills the CLI process. What it started is not reached on this platform. A CLI that already exited is not an
// error.
func killCall(_ context.Context, tree callTree, _ ...*os.File) error {
	if tree.cmd == nil || tree.cmd.Process == nil {
		return nil
	}
	if err := tree.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("kill claude CLI: %w", err)
	}
	return nil
}
