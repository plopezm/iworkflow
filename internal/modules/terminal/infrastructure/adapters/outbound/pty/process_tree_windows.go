//go:build windows

package pty

import "iworkflow/internal/core/process"

// killProcessTree kills the shell and everything it launched with taskkill /T. Windows has no session
// sweep; the parent tree is the only way to find the children. Errors are ignored: the tree may already
// be gone.
func killProcessTree(pid int) {
	_ = process.KillTree(uint32(pid))
}

// killSession is called for a shell that was already reaped. It does nothing on Windows: the reaper's
// wait released the process handle, so the pid may already belong to an unrelated process, and Windows
// has no session id that could tell the two apart. Killing the tree by that pid could end somebody
// else's program. A child that outlived its shell is reached through the session's job object instead: closing
// the console (conBackend.Close) closes the job, which kills it.
func killSession(int) {}

// hasSessionMembers reports whether a reaped shell left processes in its session. Windows has no session
// to look at, and killSession does nothing there, so there is never anything to sweep.
func hasSessionMembers(int) bool { return false }
