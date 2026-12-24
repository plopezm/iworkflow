//go:build unix && !linux

package pi

// probeForkExit reports false: this platform has no exit probe that leaves the fork unreaped, so the fork is reaped first.
func probeForkExit(_ int) bool {
	return false
}
