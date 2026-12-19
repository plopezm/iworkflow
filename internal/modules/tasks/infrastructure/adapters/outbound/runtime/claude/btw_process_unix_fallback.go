//go:build unix && !linux

package claude

// probeForkExit reports false: this platform has no way to observe an exit without reaping the fork, so the fork is
// reaped first. Residual risks of that path, accepted for these platforms:
//   - a descendant that left the group and keeps the stdout of the fork is released after btwWaitDelay but is not
//     killed, because the group is only signalled while the fork is unreaped;
//   - a cancel that lands exactly as the fork exits can signal its group after the reap, a window between the kernel
//     reap and markReaped, where a reused group id could be hit.
func probeForkExit(_ int) bool {
	return false
}
