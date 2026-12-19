//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package git

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// Compile-time check: the worktree adapter also builds the bundles that carry a base to a node.
var _ outbound.NodeBundler = (*WorktreeAdapter)(nil)

const (
	// bundleFile is the name of the bundle written into the folder the caller passed.
	bundleFile = "base.bundle"
	// plumbingTimeout bounds each quick read of the repository: refs, commit checks and counts.
	plumbingTimeout = 30 * time.Second
	// bundleTimeout bounds the creation of the bundle, which packs every object that is sent.
	bundleTimeout = 10 * time.Minute
	// sha1Length and sha256Length are the lengths of a full object name.
	sha1Length   = 40
	sha256Length = 64
	hexDigits    = "0123456789abcdefABCDEF"
)

// BundleBase resolves base in repo and writes its committed history into dir, which the caller owns. A remote-tracking
// base is refreshed first; a local base is bundled at its local tip. Only commits travel: the working tree is never read.
// The known tips the master also has become prerequisites, so the bundle carries only what is new.
func (a *WorktreeAdapter) BundleBase(ctx context.Context, repo string, base string, knownTips []string, dir string) (outbound.NodeBundle, error) {
	if err := checkRefArgument(base); err != nil {
		return outbound.NodeBundle{}, err
	}
	if dir == "" {
		return outbound.NodeBundle{}, werrors.Git("falta la carpeta del paquete")
	}
	folder, err := filepath.Abs(dir)
	if err != nil {
		return outbound.NodeBundle{}, fmt.Errorf("resolve bundle folder: %w", err)
	}
	known, err := knownCommits(ctx, repo, knownTips)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	kind, ref, err := a.resolveBase(ctx, repo, base)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	tip, err := commitAt(ctx, repo, ref, base)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	exclusions := make([]string, 0, len(known))
	for _, commit := range known {
		exclusions = append(exclusions, "^"+commit)
	}
	count, err := countNewCommits(ctx, repo, ref, exclusions)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	if count == 0 {
		return outbound.NodeBundle{}, outbound.ErrNodeBundleEmpty
	}
	path := filepath.Join(folder, bundleFile)
	if err := createBundle(ctx, repo, path, ref, exclusions); err != nil {
		return outbound.NodeBundle{}, err
	}
	return outbound.NodeBundle{Path: path, Tip: tip, Kind: kind}, nil
}

// resolveBase says where base comes from and returns the explicit full ref to bundle. A local branch wins, as git
// resolves the name; otherwise a name that starts with a configured remote is a remote-tracking base, refreshed from
// its remote before it is read, so a base pushed after the last fetch is found.
func (a *WorktreeAdapter) resolveBase(ctx context.Context, repo string, base string) (outbound.BaseKind, string, error) {
	remotes, err := gitBounded(ctx, plumbingTimeout, repo, "remote")
	if err != nil {
		return "", "", err
	}
	_, _, remoteForm := splitRemoteBranch(base, remotes)
	local, err := boundedRefExists(ctx, repo, localRefsPrefix+base)
	if err != nil {
		return "", "", err
	}
	if local {
		return outbound.BaseLocal, localRefsPrefix + base, nil
	}
	if !remoteForm {
		return "", "", missingBase(base)
	}
	if err := a.RefreshRemotes(ctx, repo); err != nil {
		return "", "", err
	}
	return outbound.BaseOrigin, remoteRefsPrefix + base, nil
}

// commitAt returns the commit that ref points to. A ref that does not resolve is a missing base.
func commitAt(ctx context.Context, repo string, ref string, base string) (string, error) {
	out, err := runBounded(ctx, plumbingTimeout, repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	if !out.success {
		return "", missingBase(base)
	}
	return strings.TrimSpace(out.stdout), nil
}

// knownCommits keeps the tips the node has that this repository also has as commits, without repeats. A tip the
// repository lacks cannot be a prerequisite, so it is dropped and the bundle is larger but still complete. A value that
// is not an object name is refused before git sees it.
func knownCommits(ctx context.Context, repo string, tips []string) ([]string, error) {
	seen := make(map[string]bool, len(tips))
	known := make([]string, 0, len(tips))
	for _, tip := range tips {
		if !isObjectName(tip) {
			return nil, werrors.Git("commit no válido: " + tip)
		}
		if seen[tip] {
			continue
		}
		seen[tip] = true
		out, err := runBounded(ctx, plumbingTimeout, repo, "cat-file", "-e", tip+"^{commit}")
		if err != nil {
			return nil, err
		}
		if out.success {
			known = append(known, tip)
		}
	}
	return known, nil
}

// countNewCommits counts the commits of ref that the exclusions do not reach. Zero means the node has all of them.
func countNewCommits(ctx context.Context, repo string, ref string, exclusions []string) (int, error) {
	args := append([]string{"rev-list", "--count", ref}, exclusions...)
	out, err := gitBounded(ctx, plumbingTimeout, repo, args...)
	if err != nil {
		return 0, err
	}
	count, err := strconv.Atoi(out)
	if err != nil {
		return 0, werrors.Git("cuenta de commits no válida: " + out)
	}
	return count, nil
}

// createBundle writes the bundle of ref, minus the exclusions, to path. A failed attempt leaves no partial file.
func createBundle(ctx context.Context, repo string, path string, ref string, exclusions []string) error {
	args := append([]string{"bundle", "create", path, ref}, exclusions...)
	out, err := runBounded(ctx, bundleTimeout, repo, args...)
	if err != nil {
		return err
	}
	if out.success {
		return nil
	}
	if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		slog.Warn("could not remove a partial bundle", "path", path, "error", removeErr)
	}
	return werrors.Git("no se pudo crear el paquete: " + out.stderr)
}

// runBounded runs one git command under its own timeout. A cancelled parent context is returned as it is; any other
// failure to run git is a domain Git error.
func runBounded(ctx context.Context, timeout time.Duration, dir string, args ...string) (result, error) {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := runRaw(bounded, dir, args...)
	if err != nil {
		if ctx.Err() != nil {
			return result{}, err
		}
		return result{}, werrors.Git(err.Error())
	}
	return out, nil
}

// gitBounded is git under its own timeout: it returns the trimmed output of a command that must succeed.
func gitBounded(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return git(bounded, dir, args...)
}

// boundedRefExists is refExists under the plumbing timeout.
func boundedRefExists(ctx context.Context, repo string, ref string) (bool, error) {
	bounded, cancel := context.WithTimeout(ctx, plumbingTimeout)
	defer cancel()
	return refExists(bounded, repo, ref)
}

// isObjectName reports whether value is a full commit name: hexadecimal, of the length of a SHA-1 or SHA-256 object.
func isObjectName(value string) bool {
	if len(value) != sha1Length && len(value) != sha256Length {
		return false
	}
	for _, r := range value {
		if !strings.ContainsRune(hexDigits, r) {
			return false
		}
	}
	return true
}

// missingBase is the typed error of a base that the repository does not have.
func missingBase(base string) error {
	return fmt.Errorf("%w: %s", outbound.ErrNodeBaseMissing, base)
}
