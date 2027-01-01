// relay_result.go is the master side of the result sync of a task (S10): the node commits the pending work of its
// worktree, the master downloads the task branch and keeps it under refs/relay/<node>/<task>, and only then does the
// node remove its worktree (Remove with WithConfirmedHead). The node never pushes and never gets credentials.
//
//nolint:wrapcheck // The container removal passes the local adapter's errors on unchanged: their text is user-visible, as in a local task.
package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
)

var _ outbound.NodeResults = (*RelayRemote)(nil)

// resultRefPrefix is where the master keeps the copies of the node branches: a ref outside refs/heads, so no checkout
// or branch listing shows them.
const resultRefPrefix string = "refs/relay/"

// FetchBranch downloads the task branch of the node worktree at worktreePath into a scratch bundle, fetches it into the
// master repository repoPath as ref, and returns the head the node named. The fetched tip must be that head: a copy
// that differs from what the node holds is an error, and the node keeps its worktree. A node that no longer has the
// branch answers outbound.ErrNodeBranchGone.
func (r *RelayRemote) FetchBranch(ctx context.Context, nodeID string, repoPath string, worktreePath string, branch string, ref string) (string, error) {
	if !strings.HasPrefix(ref, resultRefPrefix) {
		return "", fmt.Errorf("la copia de la rama debe ir bajo %s, no %s", resultRefPrefix, ref)
	}
	endpoint, client, err := r.resolve(ctx, nodeID)
	if err != nil {
		return "", err
	}
	rel, err := r.wirePath(worktreePath)
	if err != nil {
		return "", err
	}
	scratch, err := os.MkdirTemp("", "iwf-relay-result-")
	if err != nil {
		return "", fmt.Errorf("crear la carpeta de la copia: %w", err)
	}
	defer os.RemoveAll(scratch) //nolint:errcheck // the master's own scratch folder, removed whatever the outcome
	bundlePath := filepath.Join(scratch, "branch.bundle")
	file, err := os.Create(bundlePath) //nolint:gosec // a file in the scratch folder created just above
	if err != nil {
		return "", fmt.Errorf("crear el paquete de la rama: %w", err)
	}
	downloadCtx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	result, err := relayproto.DownloadBranch(downloadCtx, client, baseURL(endpoint), relayproto.BranchBundleRequest{Path: rel}, file)
	closeErr := file.Close()
	if err != nil {
		// The node answers branch_not_found when its worktree has lost the branch: the caller decides from the master copy.
		var refused *relayproto.RemoteError
		if errors.As(err, &refused) && refused.Code == relayproto.CodeBranchNotFound {
			return "", fmt.Errorf("%w: %w", outbound.ErrNodeBranchGone, err)
		}
		return "", nodeCallError("enviar la rama", err)
	}
	if closeErr != nil {
		return "", fmt.Errorf("guardar el paquete de la rama: %w", closeErr)
	}
	if _, err := gitIn(ctx, repoPath, "fetch", "--quiet", "--no-tags", bundlePath, "+refs/heads/"+branch+":"+ref); err != nil {
		return "", fmt.Errorf("copiar la rama del nodo: %w", err)
	}
	fetched, err := gitIn(ctx, repoPath, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("leer la copia de la rama: %w", err)
	}
	if fetched != result.Head {
		return "", fmt.Errorf("la copia %s no es el commit %s del nodo", fetched, result.Head)
	}
	return result.Head, nil
}

// HasResult reports whether the master repository repoPath holds ref. Only a missing ref is a false answer; any other
// failure of git is an error, so the caller keeps the result pending instead of taking it for held.
func (r *RelayRemote) HasResult(ctx context.Context, repoPath string, ref string) (bool, error) {
	if err := checkResultRef(ref); err != nil {
		return false, err
	}
	held, err := revExists(ctx, repoPath, ref)
	if err != nil {
		return false, fmt.Errorf("leer la copia de la rama: %w", err)
	}
	return held, nil
}

// ReleaseResult deletes the copy of a task branch from the master repository repoPath. It runs once the task is merged or
// discarded: the merged commits stay on the base, and a discarded task has nothing left to keep. A copy that is not there
// is not an error, and the node is never called.
func (r *RelayRemote) ReleaseResult(ctx context.Context, repoPath string, ref string) error {
	if err := checkResultRef(ref); err != nil {
		return err
	}
	held, err := r.HasResult(ctx, repoPath, ref)
	if err != nil {
		return err
	}
	if !held {
		return nil
	}
	if _, err := gitIn(ctx, repoPath, "update-ref", "-d", ref); err != nil {
		return fmt.Errorf("borrar la copia de la rama: %w", err)
	}
	return nil
}

// ResultHead returns the commit the result ref names in the master repository repoPath. A missing ref is an error.
func (r *RelayRemote) ResultHead(ctx context.Context, repoPath string, ref string) (string, error) {
	if err := checkResultRef(ref); err != nil {
		return "", err
	}
	head, err := gitIn(ctx, repoPath, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("leer la copia de la rama: %w", err)
	}
	return head, nil
}

// ListResults returns the result refs the master repository repoPath holds under refs/relay/. It reads only the master
// repository, so a node that is offline does not change the answer.
func (r *RelayRemote) ListResults(ctx context.Context, repoPath string) ([]string, error) {
	out, err := gitIn(ctx, repoPath, "for-each-ref", "--format=%(refname)", resultRefPrefix)
	if err != nil {
		return nil, fmt.Errorf("listar las copias de las ramas: %w", err)
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// requireSyncedResult is the fail-closed check of the operations that need the node's commits on the master. A branch
// that is not a result ref is refused, and so is a result the master does not hold yet: the caller is told that the
// result is not synced, and nothing is read or written.
func (r *RelayRemote) requireSyncedResult(ctx context.Context, repoPath string, ref string) error {
	if !strings.HasPrefix(ref, resultRefPrefix) {
		return notReady("la rama " + ref + " no es la copia de un nodo")
	}
	held, err := r.HasResult(ctx, repoPath, ref)
	if err != nil {
		return err
	}
	if !held {
		return resultNotSynced()
	}
	return nil
}

// requireCommit is the fail-closed check of a range: its head must be a commit the master holds. A range pinned before the
// sync names commits the master does not have yet.
func requireCommit(ctx context.Context, repoPath string, sha string) error {
	held, err := revExists(ctx, repoPath, sha)
	if err != nil {
		return fmt.Errorf("leer el rango del diff: %w", err)
	}
	if !held {
		return resultNotSynced()
	}
	return nil
}

// resultNotSynced is the typed refusal of an operation on a node task that runs before its result reached this PC. It is
// ErrNodeNotReady, so the caller keeps the task retryable, and it carries its own text for the user.
func resultNotSynced() error {
	return fmt.Errorf("%w: %w", werrors.ErrNodeNotReady, werrors.NodeResultNotSynced())
}

// checkResultRef refuses a ref outside the result namespace: the result helpers never read or write any other ref.
func checkResultRef(ref string) error {
	if !strings.HasPrefix(ref, resultRefPrefix) {
		return fmt.Errorf("la copia de la rama debe ir bajo %s, no %s", resultRefPrefix, ref)
	}
	return nil
}

// revExists reports whether rev names a commit in the repository repoPath. Only a missing commit is a false answer; any
// other failure of git is an error.
func revExists(ctx context.Context, repoPath string, rev string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// gitIn runs git in dir for the master and returns its trimmed output. A failure carries git's own message.
func gitIn(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

// CommitAll makes the WIP commit of the pending changes on the node: one commit of the worktree at path, as the local
// adapter does. It returns false when nothing was pending.
func (w *relayWorktree) CommitAll(ctx context.Context, path string, message string) (bool, error) {
	rel, err := w.remote.wirePath(path)
	if err != nil {
		return false, err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	result, err := relayproto.CommitWorktree(callCtx, w.client, baseURL(w.endpoint), relayproto.CommitWorktreeRequest{Path: rel, Message: message})
	if relayproto.IsRouteMissing(err) {
		// An older node has no commit route: the caller keeps the file it wrote and says it is not committed.
		return false, werrors.ErrNodeNeedsUpdate
	}
	if err != nil {
		return false, nodeCallError("guardar los cambios", err)
	}
	return result.Committed, nil
}

// RemoveContainer deletes the container folder of a multi-project task. The folder is this PC's, so it is removed with
// the rules of a local task: the same adapter, never a folder outside the worktrees folder, and a missing one is not an
// error.
func (w *relayWorktree) RemoveContainer(ctx context.Context, path string) error {
	local, err := git.NewWorktreeAdapter(w.remote.worktreesRoot)
	if err != nil {
		return err
	}
	return local.RemoveContainer(ctx, path)
}
