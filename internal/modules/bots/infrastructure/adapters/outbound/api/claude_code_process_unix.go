//go:build unix

package api

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"iworkflow/internal/core/process"
)

// callTree is the process tree of one CLI call: the CLI, its group, what it started, and what escaped them.
type callTree = *process.Tree

// startInGroup makes the CLI lead its own process group, so a call that is cancelled or times out kills what the CLI
// started too. Call it before Start.
func startInGroup(cmd *exec.Cmd) {
	process.SetProcessGroup(cmd)
}

// watchCall starts recording the tree of the started CLI. Call it right after Start.
func watchCall(ctx context.Context, cmd *exec.Cmd) callTree {
	return process.Watch(ctx, cmd.Process.Pid)
}

// killCall ends the CLI's tree, the group and everything it started, including processes that still hold one of pipes:
// the call's output pipes. It is called when the call ends or times out, while the pipes may still be open.
func killCall(ctx context.Context, tree callTree, pipes ...*os.File) error {
	if err := tree.Kill(ctx, pipes...); err != nil {
		return fmt.Errorf("kill the claude CLI's processes: %w", err)
	}
	return nil
}
