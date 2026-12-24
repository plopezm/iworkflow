//go:build unix && !linux

package process

import "os"

// holdersOf finds no pipe holders on this platform: the scan reads /proc, which macOS and the BSDs do not have. A
// child that escaped the process group and keeps an output pipe open is therefore only reached by the tree walk and
// the sampler here, so a call on these systems can still wait for its pipe until the caller's fallback closes it.
func holdersOf(_ []*os.File) []int {
	return nil
}
