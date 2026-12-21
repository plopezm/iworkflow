//go:build unix

package guard

import (
	"io/fs"
	"syscall"
)

// hasOtherLinks reports whether the file behind info has more than one directory entry. The inode is then reachable
// through another name that may lie outside the root, so the confinement cannot vouch for it.
func hasOtherLinks(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink > 1
}
