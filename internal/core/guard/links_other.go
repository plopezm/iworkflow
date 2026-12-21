//go:build !unix

package guard

import "io/fs"

// hasOtherLinks cannot tell on this platform; no command runs here either.
func hasOtherLinks(fs.FileInfo) bool { return false }
