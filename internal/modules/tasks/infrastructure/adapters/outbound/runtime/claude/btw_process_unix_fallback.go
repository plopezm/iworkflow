//go:build unix && !linux

package claude

// platformForkWait is how a fork is waited for here: the fork is reaped first, its stderr has a pipe of its own, and its
// pipes share one btwWaitDelay from the reap.
func platformForkWait() forkWait {
	return forkWait{probe: probeForkExit, ownStderr: true, delay: btwWaitDelay}
}

// probeForkExit reports false: this platform has no way to observe an exit without reaping the fork, so the fork is
// reaped first. Residual risks of that path, accepted for these platforms:
//   - a descendant that is still in the fork's group after the reap and holds its pipes is released after btwWaitDelay
//     but is not killed. Killing that group after the reap is not done: its id is only reserved while it has members, so
//     once the last one exits a new group leader may take the id, and the kill would reach an unrelated group;
//   - a cancel that lands between the kernel reap of the fork and markReaped, in the Wait call, signals its group after
//     the reap. If the group is empty by then, its id may already belong to another group, so that signal can reach it.
func probeForkExit(_ int) bool {
	return false
}
