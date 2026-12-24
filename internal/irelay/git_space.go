package irelay

import "errors"

// errSpaceUnknown reports a platform where the node cannot read the free space. The size check is then skipped.
var errSpaceUnknown error = errors.New("free space is not known on this platform")
