package models

import (
	"crypto/sha256"
	"encoding/hex"
)

// FileVersion is the digest of the bytes of a file as they are on disk. The editor keeps the version of the content it
// loaded and sends it back with every save, so a save can tell whether the file changed since then.
func FileVersion(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}
