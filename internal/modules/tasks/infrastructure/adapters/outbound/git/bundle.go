//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package git

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

	"iworkflow/internal/core/redact"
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
	// pinRefPrefix holds the temporary refs that pin the tip of a bundle while it is built. They are removed when the
	// build ends, on every path.
	pinRefPrefix = "refs/iwf-relay-bundle/"
	// pinMaxAge is how old a pin ref must be to count as left by a crashed build; it exceeds bundleTimeout, so a build in
	// progress never loses its pin.
	pinMaxAge = time.Hour
	// pinSuffixBytes is the random part of a pinned ref name, so concurrent builds never share one.
	pinSuffixBytes = 8
	// sha1Length and sha256Length are the lengths of a full object name.
	sha1Length   = 40
	sha256Length = 64
	hexDigits    = "0123456789abcdefABCDEF"
)

// BundleBase resolves base in repo and writes its committed history into dir, which the caller owns. A remote-tracking
// base is refreshed first; a local base is bundled at its local tip. Only commits travel: the working tree is never read.
// The known tips the master also has become prerequisites, so the bundle carries only what is new.
func (a *WorktreeAdapter) BundleBase(ctx context.Context, repo string, base string, knownTips []string, dir string) (outbound.NodeBundle, error) {
	return a.bundleBase(ctx, repo, base, knownTips, dir, bundleOptions{timeout: bundleTimeout})
}

// bundleOptions are the bounds and the test hooks of one bundle build.
type bundleOptions struct {
	// timeout bounds the creation of the bundle.
	timeout time.Duration
	// fetchTimeout bounds each remote call of a refresh of a remote-tracking base. Zero means fetchTimeout.
	fetchTimeout time.Duration
	// afterResolve, when set, runs once the base is resolved to its commit. Tests use it to move the ref.
	afterResolve func()
}

// bundleBase is BundleBase with explicit options.
func (a *WorktreeAdapter) bundleBase(ctx context.Context, repo string, base string, knownTips []string, dir string, opts bundleOptions) (outbound.NodeBundle, error) {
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
	fetchBound := opts.fetchTimeout
	if fetchBound <= 0 {
		fetchBound = fetchTimeout
	}
	kind, ref, err := a.resolveBase(ctx, repo, base, fetchBound)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	tip, err := commitAt(ctx, repo, ref, base)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	if opts.afterResolve != nil {
		opts.afterResolve()
	}
	// The count and the bundle read the same pinned commit, so a base that moves after this point cannot change them.
	sweepStalePins(ctx, repo, time.Now())
	pin, release, err := pinCommit(ctx, repo, tip)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	defer release()
	exclusions := make([]string, 0, len(known))
	for _, commit := range known {
		exclusions = append(exclusions, "^"+commit)
	}
	count, err := countNewCommits(ctx, repo, tip, exclusions)
	if err != nil {
		return outbound.NodeBundle{}, err
	}
	if count == 0 {
		return outbound.NodeBundle{}, outbound.ErrNodeBundleEmpty
	}
	path := filepath.Join(folder, bundleFile)
	if err := createBundle(ctx, repo, path, pin, tip, exclusions, opts.timeout); err != nil {
		return outbound.NodeBundle{}, err
	}
	return outbound.NodeBundle{Path: path, Tip: tip, Kind: kind}, nil
}

// resolveBase says where base comes from and returns the explicit full ref to bundle. A local branch wins, as git
// resolves the name; otherwise a name that starts with a configured remote is a remote-tracking base, refreshed from
// its remote before it is read, so a base pushed after the last fetch is found.
func (a *WorktreeAdapter) resolveBase(ctx context.Context, repo string, base string, fetchBound time.Duration) (outbound.BaseKind, string, error) {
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
	remote, branch, _ := splitRemoteBranch(base, remotes)
	if err := fetchRemoteBranch(ctx, repo, remote, branch, fetchBound); err != nil {
		return "", "", err
	}
	return outbound.BaseOrigin, remoteRefsPrefix + base, nil
}

// fetchRemoteBranch fetches only the base branch from its own remote, so a repository with other remotes (or a slow one)
// is never contacted for a base that does not live there.
//
// A failed fetch is classified by asking the remote itself: only a remote that answers that it has no such branch
// makes the base missing. Anything else (unreachable, timed out, access refused) is a refresh failure. A remote-tracking
// copy that is already here is never used in place of a refresh that failed: the stale copy would be sent as if it were
// current.
func fetchRemoteBranch(ctx context.Context, repo string, remote string, branch string, bound time.Duration) error {
	refspec := "+" + localRefsPrefix + branch + ":" + remoteRefsPrefix + remote + "/" + branch
	// The fetch and the classification that follows a failed fetch share this deadline: a refresh never takes more than bound.
	deadline := time.Now().Add(bound)
	out, err := runBounded(ctx, bound, repo, "fetch", "--quiet", remote, refspec)
	if err != nil {
		return refreshCause(ctx, err, remote, branch)
	}
	if out.success {
		return nil
	}
	lacks, err := remoteLacksBranch(ctx, repo, remote, branch, deadline)
	if err != nil {
		return refreshCause(ctx, err, remote, branch)
	}
	if lacks {
		return missingBase(remote + "/" + branch)
	}
	return refreshFailed(remote, branch, out.stderr)
}

// lsRemoteNoMatch is the exit status of `git ls-remote --exit-code` when the remote lists no ref that matches.
const lsRemoteNoMatch = 2

// remoteLacksBranch asks the remote whether it has branch. It is true only when the remote answers that it has no such
// branch. A remote that cannot be asked (unreachable, timed out, access refused) is an error, never a missing branch.
func remoteLacksBranch(ctx context.Context, repo string, remote string, branch string, deadline time.Time) (bool, error) {
	// The question gets only the time the fetch left before deadline, never a full bound of its own.
	out, err := runBounded(ctx, time.Until(deadline), repo, "ls-remote", "--exit-code", remote, localRefsPrefix+branch)
	if err != nil {
		return false, err
	}
	switch out.exitCode {
	case 0:
		return false, nil
	case lsRemoteNoMatch:
		return true, nil
	default:
		return false, fmt.Errorf("ls-remote %s: %s", remote, out.stderr)
	}
}

// refreshCause returns the cause of a remote call that failed without an answer. A cancelled parent context is returned as
// it is; a timeout or any other failure to reach the remote is a refresh failure.
func refreshCause(ctx context.Context, err error, remote string, branch string) error {
	if ctx.Err() != nil {
		// The cancel is kept for the caller; its text is redacted like any other text of a remote call.
		return redactedError{text: redact.RemoteText(err.Error()), cause: err}
	}
	return refreshFailed(remote, branch, err.Error())
}

// refreshFailed is the refresh failure of remote/branch. The cause goes to the log only: git output can carry a URL.
func refreshFailed(remote string, branch string, cause string) error {
	// git output can carry the URL of the remote with its credentials: the log gets the redacted text only.
	slog.Warn("could not refresh the base from its remote", "remote", remote, "branch", branch, "cause", redact.RemoteText(cause))
	return werrors.NodeBaseRefreshFailed(remote + "/" + branch)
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

// countNewCommits counts the commits of the pinned commit that the exclusions do not reach. Zero means the node has all
// of them.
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

// pinCommit points a temporary ref at commit, so the bundle can name it. It returns the ref and a release func that
// deletes the ref; the caller defers release on every path.
func pinCommit(ctx context.Context, repo string, commit string) (string, func(), error) {
	suffix := make([]byte, pinSuffixBytes)
	if _, err := rand.Read(suffix); err != nil {
		return "", nil, fmt.Errorf("random bundle ref: %w", err)
	}
	ref := pinRefPrefix + strconv.FormatInt(time.Now().Unix(), 10) + "-" + hex.EncodeToString(suffix)
	out, err := runBounded(ctx, plumbingTimeout, repo, "update-ref", ref, commit)
	if err != nil {
		return "", nil, err
	}
	if !out.success {
		return "", nil, werrors.Git("no se pudo fijar la base: " + out.stderr)
	}
	release := func() {
		// Cleanup must run even when ctx was cancelled, so it gets its own bound and ignores the cancel.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), plumbingTimeout)
		defer cancel()
		if removed, err := runRaw(cleanup, repo, "update-ref", "-d", ref); err != nil || !removed.success {
			slog.Warn("could not remove a temporary bundle ref", "ref", ref)
		}
	}
	return ref, release, nil
}

// sweepStalePins deletes the pin refs a crashed build left behind: those named without a time (older format) or older than
// pinMaxAge. It is best effort; a failure is logged and never stops the build.
func sweepStalePins(ctx context.Context, repo string, now time.Time) {
	out, err := gitBounded(ctx, plumbingTimeout, repo, "for-each-ref", "--format=%(refname)", pinRefPrefix)
	if err != nil {
		slog.Warn("could not list the temporary bundle refs", "error", err)
		return
	}
	for _, ref := range strings.Fields(out) {
		if !isStalePin(ref, now) {
			continue
		}
		if removed, err := runBounded(ctx, plumbingTimeout, repo, "update-ref", "-d", ref); err != nil || !removed.success {
			slog.Warn("could not remove a stale temporary bundle ref", "ref", ref)
		}
	}
}

// isStalePin reports whether a pin ref was left by a crashed build: its name carries no creation time, or an old one.
func isStalePin(ref string, now time.Time) bool {
	name := strings.TrimPrefix(ref, pinRefPrefix)
	stamp, _, found := strings.Cut(name, "-")
	if !found {
		return true
	}
	created, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return true
	}
	return now.Sub(time.Unix(created, 0)) > pinMaxAge
}

// createBundle writes the bundle of ref, minus the exclusions, to path, and checks that it delivers tip. Every failed
// attempt, including a timeout, a cancelled context or a bundle that does not carry tip, removes the file, so no partial
// bundle is left behind.
func createBundle(ctx context.Context, repo string, path string, ref string, tip string, exclusions []string, timeout time.Duration) error {
	succeeded := false
	defer func() {
		if succeeded {
			return
		}
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			slog.Warn("could not remove a partial bundle", "path", path, "error", removeErr)
		}
	}()
	args := append([]string{"bundle", "create", path, ref}, exclusions...)
	out, err := runBounded(ctx, timeout, repo, args...)
	if err != nil {
		return err
	}
	if !out.success {
		return werrors.Git("no se pudo crear el paquete: " + out.stderr)
	}
	if err := verifyBundleTip(ctx, repo, path, tip); err != nil {
		return err
	}
	succeeded = true
	return nil
}

// verifyBundleTip checks that the bundle at path lists tip among its heads, so the node receives the commit that the
// master reports as the Tip. Any other content is outbound.ErrNodeBundleTipMismatch.
func verifyBundleTip(ctx context.Context, repo string, path string, tip string) error {
	out, err := runBounded(ctx, plumbingTimeout, repo, "bundle", "list-heads", path)
	if err != nil {
		return err
	}
	if !out.success {
		return werrors.Git("no se pudo leer el paquete: " + out.stderr)
	}
	for _, line := range strings.Split(out.stdout, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == tip {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", outbound.ErrNodeBundleTipMismatch, tip)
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
