// Package relayprototest holds the test-only helpers shared by the relay tests. The relay code never imports it.
package relayprototest

import "strings"

// credentialWords are the fragments that mark a name as one that could carry a credential, in any case.
var credentialWords = []string{"token", "password", "passwd", "secret", "credential", "key", "auth", "cookie", "bearer", "private"}

// IsCredentialName reports whether name contains a credential word, in any case. The wire-type walk in relayproto and the
// request scan in tests/modules/tasks both use it, so the word list lives in one place.
func IsCredentialName(name string) bool {
	lower := strings.ToLower(name)
	for _, word := range credentialWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}
