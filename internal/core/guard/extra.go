package guard

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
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

// Mount is an extra root as a sandbox binds it: its real location and whether the command may write to it.
type Mount struct {
	Path  string
	Write bool
}

// WorkspacesRoot is the directory of the sandbox where the extra roots are mounted. The extra root with index i is mounted
// at MountPoint(i), so a command finds each assigned directory by its position.
const WorkspacesRoot string = "/workspaces"

// MountPoint returns the path inside a sandbox where the extra root with the given index (counted from 0) is mounted.
func MountPoint(index int) string {
	return WorkspacesRoot + "/" + strconv.Itoa(index+1)
}

// extraRoot returns the configured path of the extra root that confines target, which is already resolved, for the action.
// It returns "" when no extra root does. A root that is gone is skipped, and so is a root that does not confine the target.
// A target that names a secret (see secretPath) is never confined by an extra root: it asks the user as before.
func (g *Guard) extraRoot(ctx context.Context, req Request, resolved string) (string, error) {
	if g.extra == nil {
		return "", nil
	}
	roots, err := g.extra(ctx, req.Actor)
	if err != nil {
		return "", fmt.Errorf("look up extra roots of %s: %w", req.Actor, err)
	}
	for _, extra := range roots {
		if req.Action != ActionRead && !extra.Write {
			continue
		}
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
		rel, err := filepath.Rel(realRoot, resolved)
		if err != nil {
			return "", fmt.Errorf("relate %s to extra root: %w", resolved, err)
		}
		if secretPath(rel) {
			continue
		}
		return extra.Path, nil
	}
	return "", nil
}

// secretPatterns name the files an extra root never exposes without the user's grant: dotenv files, key and certificate
// files, credential files of common tools. They are matched against the base name.
var secretPatterns = []string{".env*", "*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", ".netrc", ".npmrc", ".pypirc", ".git-credentials"}

// secretPath reports whether rel, a path inside a workspace, names a secret: any file under a .git directory, or a file
// that matches secretPatterns. A public key ("*.pub") is not a secret. The rule is conservative: a match only asks the user.
func secretPath(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".git" {
			return true
		}
	}
	base := filepath.Base(rel)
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

// mounts returns the extra roots of actor as sandbox mounts, in the order of the lookup. A lookup error fails the run.
func (e *Executor) mounts(ctx context.Context, actor string) ([]Mount, error) {
	if e.extra == nil {
		return nil, nil
	}
	roots, err := e.extra(ctx, actor)
	if err != nil {
		return nil, fmt.Errorf("look up extra roots of %s: %w", actor, err)
	}
	var mounts []Mount
	for _, root := range roots {
		mount, ok, err := mountOf(root)
		if err != nil {
			return nil, err
		}
		if ok {
			mounts = append(mounts, mount)
		}
	}
	return mounts, nil
}

// mountOf builds the mount of an extra root for a sandbox: its real location. A root that is gone is not mounted.
func mountOf(root ExtraRoot) (Mount, bool, error) {
	real, err := filepath.EvalSymlinks(root.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return Mount{}, false, nil
	}
	if err != nil {
		return Mount{}, false, fmt.Errorf("resolve extra root %s: %w", root.Path, err)
	}
	return Mount{Path: real, Write: root.Write}, true, nil
}
