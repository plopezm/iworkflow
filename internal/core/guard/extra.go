package guard

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ExtraRoot is a directory outside an actor's root that the user assigned to it, such as a workspace. Write says whether
// write and edit may change the files in it; read is always allowed. Path is the real location the directory had when it was
// assigned. On every use the guard resolves Path again, and it grants only while Path still is its own real location: a
// directory that was moved, deleted, or replaced by a link grants nothing.
type ExtraRoot struct {
	Path  string
	Write bool
}

// ExtraRootLookup returns the extra roots assigned to actor. It is called on every use, so a change applies to the next
// action. It returns nil when the actor has none. A lookup error refuses the action: it never falls back to a grant.
type ExtraRootLookup func(ctx context.Context, actor string) ([]ExtraRoot, error)

// extraCandidate is an extra root that holds the target. usable says its path is still its own real location; a root that is
// not usable grants nothing, but it still decides, so the actor's own root cannot allow what the assignment refuses.
type extraCandidate struct {
	root   ExtraRoot
	real   string
	usable bool
}

// extraRoot decides the request for a target outside the actor's root, against the extra roots that hold the resolved target. The
// deepest such root decides: its mode, its secret rule and its usability. A target inside the actor's root never reaches it: the
// actor's directory has full permissions there, whatever an assignment inside it says. Two roots of the same depth decide in
// favour of the refusal, then of the read-only one.
//
// It returns the configured path of the deciding root, with confined true, when that root allows the action. It returns "" with
// confined true when the deciding root refuses it (read-only for a write, a secret file, or a path that is no longer its own
// real location): the caller then asks the user and does not fall back to the actor's root. It returns "" with confined false
// when no extra root holds the target. A root that is gone is skipped.
func (g *Guard) extraRoot(ctx context.Context, req Request, resolved string) (string, bool, error) {
	if g.extra == nil {
		return "", false, nil
	}
	roots, err := g.extra(ctx, req.Actor)
	if err != nil {
		return "", false, fmt.Errorf("look up extra roots of %s: %w", req.Actor, err)
	}
	var deepest extraCandidate
	found := false
	for _, extra := range roots {
		realRoot, _, err := resolvePath(extra.Path, resolved)
		if err != nil {
			if errors.Is(err, ErrInvalidRoot) {
				continue
			}
			return "", false, fmt.Errorf("resolve extra root %s: %w", extra.Path, err)
		}
		if !within(realRoot, resolved) {
			continue
		}
		candidate := extraCandidate{root: extra, real: realRoot, usable: realRoot == filepath.Clean(extra.Path)}
		if !found || deeper(candidate, deepest) {
			deepest, found = candidate, true
		}
	}
	if !found {
		return "", false, nil
	}
	if !deepest.usable {
		return "", true, nil
	}
	rel, err := filepath.Rel(deepest.real, resolved)
	if err != nil {
		return "", false, fmt.Errorf("relate %s to extra root: %w", resolved, err)
	}
	if SecretPath(rel) {
		return "", true, nil
	}
	if req.Action != ActionRead && !deepest.root.Write {
		return "", true, nil
	}
	return deepest.root.Path, true, nil
}

// deeper reports whether candidate decides over other: the longer real path is the deeper root; at the same depth a root that
// is not usable decides, then a read-only one.
func deeper(candidate, other extraCandidate) bool {
	if len(candidate.real) != len(other.real) {
		return len(candidate.real) > len(other.real)
	}
	if candidate.usable != other.usable {
		return !candidate.usable
	}
	return !candidate.root.Write && other.root.Write
}

// secretPatterns name the files an extra root never exposes without the user's grant: dotenv files, key, certificate and
// credential files of common tools. They are matched against the base name, case-insensitively.
var secretPatterns = []string{
	".env*", "*.env", "*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.ppk",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", ".netrc", ".npmrc", ".pypirc", ".git-credentials", "credentials*",
}

// SecretPath reports whether rel, a path inside a workspace or a repository, names a secret: any file under a .git directory, the
// .docker/config.json file, or a file that matches secretPatterns, compared case-insensitively. A public key ("*.pub") is not
// a secret. The rule is conservative: a match only asks the user.
func SecretPath(rel string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	for _, part := range parts {
		if part == ".git" {
			return true
		}
	}
	if n := len(parts); n >= 2 && parts[n-2] == ".docker" && parts[n-1] == "config.json" {
		return true
	}
	base := parts[len(parts)-1]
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
