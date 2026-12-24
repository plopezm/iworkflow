package guard

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ExtraRoot is a directory outside an actor's root that the user assigned to it, such as a workspace. Write says whether
// write and edit may change the files in it; read is always allowed. Path is the location as it was assigned: the guard
// resolves its real location on every use, so a moved or deleted directory grants nothing at its old place.
type ExtraRoot struct {
	Path  string
	Write bool
}

// ExtraRootLookup returns the extra roots assigned to actor. It is called on every use, so a change applies to the next
// action. It returns nil when the actor has none. A lookup error refuses the action: it never falls back to a grant.
type ExtraRootLookup func(ctx context.Context, actor string) ([]ExtraRoot, error)

// extraRoot returns the configured path of the extra root that confines target, which is already resolved, for the action.
// It returns "" when no extra root does. A root that is gone is skipped, and so is a root that does not confine the target.
// When several roots confine the target (they nest), the deepest one decides: it alone sets whether the action may write, so
// a read-only workspace inside a writable one is not writable. Two roots of the same depth decide in favour of the read-only
// one. A target that names a secret (see secretPath) is never confined by an extra root: it asks the user as before.
func (g *Guard) extraRoot(ctx context.Context, req Request, resolved string) (string, error) {
	if g.extra == nil {
		return "", nil
	}
	roots, err := g.extra(ctx, req.Actor)
	if err != nil {
		return "", fmt.Errorf("look up extra roots of %s: %w", req.Actor, err)
	}
	var deepest ExtraRoot
	var deepestReal string
	found := false
	for _, extra := range roots {
		realRoot, _, err := resolvePath(extra.Path, resolved)
		if err != nil {
			if errors.Is(err, ErrInvalidRoot) {
				continue
			}
			return "", fmt.Errorf("resolve extra root %s: %w", extra.Path, err)
		}
		if !within(realRoot, resolved) {
			continue
		}
		// Every root that confines the target lies on the same chain of directories, so the longer real path is the deeper one.
		if !found || len(realRoot) > len(deepestReal) || (len(realRoot) == len(deepestReal) && !extra.Write) {
			found, deepest, deepestReal = true, extra, realRoot
		}
	}
	if !found {
		return "", nil
	}
	rel, err := filepath.Rel(deepestReal, resolved)
	if err != nil {
		return "", fmt.Errorf("relate %s to extra root: %w", resolved, err)
	}
	if secretPath(rel) {
		return "", nil
	}
	if req.Action != ActionRead && !deepest.Write {
		return "", nil
	}
	return deepest.Path, nil
}

// secretPatterns name the files an extra root never exposes without the user's grant: dotenv files, key and certificate
// files, credential files of common tools. They are matched against the base name.
var secretPatterns = []string{".env*", "*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", ".netrc", ".npmrc", ".pypirc", ".git-credentials"}

// secretPath reports whether rel, a path inside a workspace, names a secret: any file under a .git directory, or a file
// that matches secretPatterns, compared case-insensitively. A public key ("*.pub") is not a secret. The rule is conservative:
// a match only asks the user.
func secretPath(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(rel))
	if strings.HasSuffix(base, ".pub") {
		return false
	}
	for _, pattern := range secretPatterns {
		if matched, _ := filepath.Match(pattern, base); matched {
			return true
		}
	}
	return false
}
