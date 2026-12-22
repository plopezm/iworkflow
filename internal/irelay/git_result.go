package irelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"iworkflow/internal/core/relayproto"
)

// stepBundleWritten is the failpoint step that runs once a branch bundle is written and before the branch is checked again.
const stepBundleWritten string = "bundle written"

// The result sync of a task (S10) on the node: the node commits the pending work of a task worktree, sends the task
// branch as a bundle the master fetches, and removes the worktree only after the master confirms the head it fetched.
// Every route serves task worktrees of this node only, found by their path, as the diff routes do.

// nodeCommitName and nodeCommitEmail are the author of a commit made on the node when the node has no git identity of
// its own. The master's identity is never sent, so the node never commits as someone else.
const (
	nodeCommitName  string = "irelay"
	nodeCommitEmail string = "irelay@localhost.invalid"
)

func (h *GitHandler) commitWorktree(w http.ResponseWriter, r *http.Request) {
	result, err := h.commit(r)
	h.answer(w, r, result, err)
}

// commit makes one commit of the pending changes of a task worktree. It stages every change, as the master's own commit
// does, and commits nothing when nothing is pending.
func (h *GitHandler) commit(r *http.Request) (relayproto.CommitWorktreeResult, error) {
	ctx := r.Context()
	var req relayproto.CommitWorktreeRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.CommitWorktreeResult{}, err
	}
	if strings.TrimSpace(req.Message) == "" || len(req.Message) > relayproto.MaxCommitMessageBytes {
		return relayproto.CommitWorktreeResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the commit message is empty or longer than %d bytes", relayproto.MaxCommitMessageBytes)
	}
	folder, _, err := h.taskWorktree(ctx, req.Path)
	if err != nil {
		return relayproto.CommitWorktreeResult{}, err
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, folder, "add", "-A"); err != nil {
		return relayproto.CommitWorktreeResult{}, err
	}
	pending, err := h.hasStagedChanges(ctx, folder)
	if err != nil {
		return relayproto.CommitWorktreeResult{}, err
	}
	if !pending {
		return relayproto.CommitWorktreeResult{Committed: false}, nil
	}
	identity, err := h.commitIdentity(ctx, folder)
	if err != nil {
		return relayproto.CommitWorktreeResult{}, err
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, folder, append(identity, "commit", "-q", "-m", req.Message)...); err != nil {
		return relayproto.CommitWorktreeResult{}, err
	}
	return relayproto.CommitWorktreeResult{Committed: true}, nil
}

// hasStagedChanges reports whether the index differs from HEAD. git diff --quiet exits 1 when it differs and 0 when it does
// not; any other failure is an error, so the caller never commits after a check that did not answer.
func (h *GitHandler) hasStagedChanges(ctx context.Context, folder string) (bool, error) {
	_, err := runGit(ctx, h.limits.GitTimeout, folder, "diff", "--cached", "--quiet")
	if err == nil {
		return false, nil
	}
	var failure *gitFailure
	if errors.As(err, &failure) && failure.code == 1 {
		return true, nil
	}
	return false, err
}

// worktreeDirty reports whether the worktree folder holds work that a removal would lose: a change to a tracked file, or a
// file that is neither tracked nor ignored. Ignored files are left out, as git leaves them out of its own status.
func (h *GitHandler) worktreeDirty(ctx context.Context, folder string) (bool, error) {
	out, err := runGit(ctx, h.limits.GitTimeout, folder, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return out != "", nil
}

// commitIdentity returns the git options that give a commit an author. A name or an e-mail the node has configured is
// used as it is; a missing one is replaced by the node's own fallback.
func (h *GitHandler) commitIdentity(ctx context.Context, folder string) ([]string, error) {
	fallbacks := [][2]string{{"user.name", nodeCommitName}, {"user.email", nodeCommitEmail}}
	var options []string
	for _, fallback := range fallbacks {
		value, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "config", "--get", fallback[0])
		if err != nil {
			return nil, err
		}
		if code != 0 || strings.TrimSpace(value) == "" {
			options = append(options, "-c", fallback[0]+"="+fallback[1])
		}
	}
	return options, nil
}

// taskWorktree resolves the folder of a task worktree of this node and the task branch checked out in it. A folder that
// is not a worktree, or a worktree that is not on a task branch, is refused.
func (h *GitHandler) taskWorktree(ctx context.Context, rel string) (string, string, error) {
	folder, err := h.worktreeTarget(rel)
	if err != nil {
		return "", "", err
	}
	if !isWorktreeFolder(folder) {
		return "", "", newAPIError(http.StatusNotFound, relayproto.CodeInvalidPath, "%s is not a worktree of this node", rel)
	}
	branch, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", "", err
	}
	branch = strings.TrimSpace(branch)
	if code != 0 || branch == "" {
		return "", "", newAPIError(http.StatusConflict, relayproto.CodeNotTaskBranch, "%s is not on a branch", rel)
	}
	if err := h.validateTaskBranch(ctx, branch); err != nil {
		return "", "", err
	}
	return folder, branch, nil
}

func (h *GitHandler) branchBundle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req relayproto.BranchBundleRequest
	if err := decodeRequest(r, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	folder, branch, err := h.taskWorktree(ctx, req.Path)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	bundle, head, err := h.exportBranch(ctx, folder, branch)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	defer os.Remove(bundle)      //nolint:errcheck // the node's own temporary bundle; a leftover is swept with the incoming folder
	file, err := os.Open(bundle) //nolint:gosec // the bundle is a file this handler created a moment ago
	if err != nil {
		h.fail(w, r, err)
		return
	}
	defer file.Close() //nolint:errcheck // read-only file
	info, err := file.Stat()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set(relayproto.BranchHeadHeader, head)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, file); err != nil {
		h.logger.WarnContext(ctx, "the branch bundle stopped while it was sent", "path", req.Path, "error", err)
	}
}

// exportBranch writes a bundle of the task branch into the incoming folder and returns its path and the head it holds.
// The bundle carries only the commits after the base the node recorded, so the master already has the rest. A branch
// that moved while the bundle was written is refused, so the head named is always the head the bundle delivers.
func (h *GitHandler) exportBranch(ctx context.Context, folder string, branch string) (string, string, error) {
	ref := branchRef(branch)
	found, err := h.refExists(ctx, folder, ref)
	if err != nil {
		return "", "", err
	}
	if !found {
		return "", "", newAPIError(http.StatusNotFound, relayproto.CodeBranchNotFound, "the branch %s does not exist on this node", branch)
	}
	head, err := runGit(ctx, h.limits.GitTimeout, folder, "rev-parse", "--verify", ref)
	if err != nil {
		return "", "", err
	}
	base, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "config", "--get", baseConfigKey(branch))
	if err != nil {
		return "", "", err
	}
	file, _, err := h.createIncoming()
	if err != nil {
		return "", "", err
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", "", fmt.Errorf("close the bundle file: %w", err)
	}
	args := []string{"bundle", "create", path, ref}
	if code == 0 && strings.TrimSpace(base) != "" && strings.TrimSpace(base) != head {
		args = append(args, "^"+strings.TrimSpace(base))
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, folder, args...); err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	if err := h.hook(stepBundleWritten); err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	again, err := runGit(ctx, h.limits.GitTimeout, folder, "rev-parse", "--verify", ref)
	if err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	if again != head {
		_ = os.Remove(path)
		return "", "", newAPIError(http.StatusConflict, relayproto.CodeHeadMoved, "the branch %s moved while its bundle was written; ask again", branch)
	}
	return path, head, nil
}

// confirmHead refuses a removal whose confirmed head is not the head of the branch. A branch that is already gone has
// nothing to confirm, so the removal goes on. The caller holds the repo lock.
func (h *GitHandler) confirmHead(ctx context.Context, cacheDir string, branch string, confirmed string) error {
	found, err := h.refExists(ctx, cacheDir, branchRef(branch))
	if err != nil || !found {
		return err
	}
	head, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "rev-parse", "--verify", branchRef(branch))
	if err != nil {
		return err
	}
	if head != confirmed {
		return newAPIError(http.StatusConflict, relayproto.CodeHeadNotConfirmed, "the branch %s is not at the confirmed commit; the worktree is kept", branch)
	}
	return nil
}
