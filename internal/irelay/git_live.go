package irelay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"iworkflow/internal/core/relayproto"
)

// baseConfigKey is where the node keeps the base commit of a task branch: a key of the branch section of the cache
// repository, which every worktree of the cache shares. Git removes the section with the branch, so the record never
// outlives the branch.
func baseConfigKey(branch string) string {
	return "branch." + branch + ".iwfbase"
}

// recordBase stores the commit that base names as the base of branch, so a later diff does not need the master.
func (h *GitHandler) recordBase(ctx context.Context, cacheDir string, branch string, base string) error {
	sha, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "rev-parse", "--verify", base+"^{commit}")
	if err != nil {
		return err
	}
	_, err = runGit(ctx, h.limits.GitTimeout, cacheDir, "config", baseConfigKey(branch), sha)
	return err
}

// gitExit runs git like runGit, but also returns the exit code of a command that ran, with its raw stdout. A non-zero
// exit is not always a failure: diff --no-index exits 1 when the files differ, and config --get exits 1 for a key that
// is not set. A command that could not run, or that ran past its time limit, is still an error.
func gitExit(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, int, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"-c", "credential.helper="}, args...)
	cmd := exec.CommandContext(cmdCtx, "git", full...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	cmd.WaitDelay = gitWaitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	joined := strings.Join(args, " ")
	err := cmd.Run()
	if err == nil {
		return stdout.String(), 0, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", -1, fmt.Errorf("git %s stopped: %w", joined, ctxErr)
	}
	if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
		return "", -1, &gitTimeoutError{args: joined, limit: timeout}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return stdout.String(), exit.ExitCode(), nil
	}
	return "", -1, fmt.Errorf("run git %s: %w", joined, err)
}

// worktreeDiff answers the diff of one task worktree of this node.
func (h *GitHandler) worktreeDiff(w http.ResponseWriter, r *http.Request) {
	result, err := h.diff(r)
	h.answer(w, r, result, err)
}

// diff computes the diff the master shows for a task. The base is the one recorded when the worktree was created, so
// the answer needs no master state and survives a restart of the master.
func (h *GitHandler) diff(r *http.Request) (relayproto.WorktreeDiffResult, error) {
	ctx := r.Context()
	var req relayproto.WorktreeDiffRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	if req.Mode != relayproto.DiffLive && req.Mode != relayproto.DiffCommitted {
		return relayproto.WorktreeDiffResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the diff mode %q is not known", req.Mode)
	}
	folder, err := h.worktreeTarget(req.Path)
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	if !isWorktreeFolder(folder) {
		return relayproto.WorktreeDiffResult{}, newAPIError(http.StatusNotFound, relayproto.CodeInvalidPath, "%s is not a worktree of this node", req.Path)
	}
	branch, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	branch = strings.TrimSpace(branch)
	if code != 0 || branch == "" {
		return relayproto.WorktreeDiffResult{}, newAPIError(http.StatusConflict, relayproto.CodeNotTaskBranch, "%s is not on a branch", req.Path)
	}
	base, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "config", "--get", baseConfigKey(branch))
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	if code != 0 {
		return relayproto.WorktreeDiffResult{}, newAPIError(http.StatusConflict, relayproto.CodeBaseNotTransferred, "no base is recorded for %s", req.Path)
	}
	return h.diffAgainst(ctx, folder, strings.TrimSpace(base), req.Mode)
}

// diffAgainst builds the diff of folder against the merge base with base. In live mode the tracked edits and the new
// untracked files are included; in committed mode only the commits of the branch are.
func (h *GitHandler) diffAgainst(ctx context.Context, folder string, base string, mode relayproto.DiffMode) (relayproto.WorktreeDiffResult, error) {
	timeout := h.limits.GitTimeout
	mergeBase, err := runGit(ctx, timeout, folder, "merge-base", base, "HEAD")
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	stat, err := runGit(ctx, timeout, folder, diffArgs(mode, mergeBase, "--stat")...)
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	patch, err := runGit(ctx, timeout, folder, diffArgs(mode, mergeBase)...)
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	log, err := runGit(ctx, timeout, folder, "log", "--oneline", mergeBase+"..HEAD")
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	if mode == relayproto.DiffLive {
		untrackedStat, untrackedPatch, err := h.untracked(ctx, folder)
		if err != nil {
			return relayproto.WorktreeDiffResult{}, err
		}
		stat += untrackedStat
		patch += untrackedPatch
	}
	stat, statCut := cutText(stat, relayproto.MaxDiffStatBytes)
	patch, patchCut := cutText(patch, relayproto.MaxDiffPatchBytes)
	commits := []string{}
	if log != "" {
		commits = strings.Split(log, "\n")
	}
	return relayproto.WorktreeDiffResult{Stat: stat, Patch: patch, Truncated: statCut || patchCut, Commits: commits}, nil
}

// diffArgs is the git diff of a mode against mergeBase. A live diff compares the working tree with the merge base; a
// committed one compares the committed tip of the branch.
func diffArgs(mode relayproto.DiffMode, mergeBase string, extra ...string) []string {
	args := append([]string{"diff"}, extra...)
	args = append(args, mergeBase)
	if mode == relayproto.DiffCommitted {
		args = append(args, "HEAD")
	}
	return args
}

// untracked returns the diffstat and the patch of the new files of the worktree, which git diff does not show.
// Each file is compared with /dev/null, so git exits 1 when it has content: that is the answer, not a failure.
func (h *GitHandler) untracked(ctx context.Context, folder string) (string, string, error) {
	list, _, err := gitExit(ctx, h.limits.GitTimeout, folder, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", "", err
	}
	var stat, patch strings.Builder
	for _, file := range strings.Split(list, "\x00") {
		if file == "" {
			continue
		}
		fileStat, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "diff", "--no-index", "--stat", "--", "/dev/null", file)
		if err != nil || (code != 0 && code != 1) {
			return "", "", fmt.Errorf("diff the untracked file %s: %w", file, errOrExit(err, code))
		}
		filePatch, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "diff", "--no-index", "--", "/dev/null", file)
		if err != nil || (code != 0 && code != 1) {
			return "", "", fmt.Errorf("diff the untracked file %s: %w", file, errOrExit(err, code))
		}
		stat.WriteString(fileStat)
		patch.WriteString(filePatch)
	}
	return stat.String(), patch.String(), nil
}

func errOrExit(err error, code int) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("git exited with %d", code)
}

// cutText keeps at most limit bytes of text, cut at a whole rune, and reports whether it cut.
func cutText(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}
