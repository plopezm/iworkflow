package irelay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"iworkflow/internal/core/relayproto"
)

const (
	// maxUntrackedFiles bounds how many new files one live diff lists. The files past it are left out and the diff is
	// flagged Truncated.
	maxUntrackedFiles int = 200

	// maxUntrackedFileBytes bounds the size of one new file the live diff reads. A larger file is left out and the diff is
	// flagged Truncated.
	maxUntrackedFileBytes int64 = 256 << 10

	// maxUntrackedListBytes bounds the list git gives of the new files. A longer list is cut and the diff is flagged.
	maxUntrackedListBytes int = 256 << 10

	// maxGitStderrBytes bounds the stderr kept from one git command: enough for the message git gives, not a log dump.
	maxGitStderrBytes int = 4 << 10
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

// gitOutput is what one git command wrote: its stdout up to the limit it ran with, its stderr, its exit code, and whether
// its stdout was cut at the limit. A cut command was stopped, so its exit code is not known and is -1.
type gitOutput struct {
	Stdout    string
	Stderr    string
	Code      int
	Truncated bool
}

// boundedBuffer keeps the first limit bytes written to it and drops the rest. The first overflow calls onOverflow, which
// stops the command that writes it.
type boundedBuffer struct {
	buf        bytes.Buffer
	limit      int
	truncated  bool
	onOverflow func()
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	room := max(b.limit-b.buf.Len(), 0)
	if len(p) <= room {
		b.buf.Write(p)
		return len(p), nil
	}
	b.buf.Write(p[:room])
	if !b.truncated {
		b.truncated = true
		b.onOverflow()
	}
	return len(p), nil
}

// gitBounded runs git in dir like gitExit, but keeps only the first limit bytes of its stdout: a command whose output runs
// past that is stopped there and reported Truncated, so a large diff is never held whole in memory. Its stderr is kept up
// to maxGitStderrBytes. A command that could not run, or that ran past its time limit, is an error; a non-zero exit is
// the answer and is returned in Code.
func gitBounded(ctx context.Context, timeout time.Duration, dir string, limit int, args ...string) (gitOutput, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"-c", "credential.helper="}, args...)
	cmd := exec.CommandContext(cmdCtx, "git", full...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	cmd.WaitDelay = gitWaitDelay
	stdout := &boundedBuffer{limit: limit, onOverflow: cancel}
	stderr := &boundedBuffer{limit: maxGitStderrBytes, onOverflow: func() {}}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	joined := strings.Join(args, " ")
	err := cmd.Run()
	out := gitOutput{Stdout: stdout.buf.String(), Stderr: strings.TrimSpace(stderr.buf.String()), Truncated: stdout.truncated}
	if out.Truncated {
		out.Code = -1
		return out, nil
	}
	if err == nil {
		return out, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return gitOutput{}, fmt.Errorf("git %s stopped: %w", joined, ctxErr)
	}
	if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
		return gitOutput{}, &gitTimeoutError{args: joined, limit: timeout}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		out.Code = exit.ExitCode()
		return out, nil
	}
	return gitOutput{}, fmt.Errorf("run git %s: %w", joined, err)
}

// diffOutput runs one git diff whose stdout is bounded by limit. A non-zero exit fails the diff; a cut output is the
// answer up to the limit, which the caller flags as Truncated.
func diffOutput(ctx context.Context, timeout time.Duration, dir string, limit int, args ...string) (gitOutput, error) {
	out, err := gitBounded(ctx, timeout, dir, limit, args...)
	if err != nil {
		return gitOutput{}, err
	}
	if !out.Truncated && out.Code != 0 {
		return gitOutput{}, &gitFailure{args: strings.Join(args, " "), code: out.Code, stderr: out.Stderr}
	}
	return out, nil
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
// untracked files are included; in committed mode only the commits of the branch are. The stat and the patch are read
// up to their caps, and the new files take what the tracked output leaves of each cap.
func (h *GitHandler) diffAgainst(ctx context.Context, folder string, base string, mode relayproto.DiffMode) (relayproto.WorktreeDiffResult, error) {
	timeout := h.limits.GitTimeout
	mergeBase, err := runGit(ctx, timeout, folder, "merge-base", base, "HEAD")
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	stat, err := diffOutput(ctx, timeout, folder, relayproto.MaxDiffStatBytes, diffArgs(mode, mergeBase, "--stat")...)
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	patch, err := diffOutput(ctx, timeout, folder, relayproto.MaxDiffPatchBytes, diffArgs(mode, mergeBase)...)
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	log, err := runGit(ctx, timeout, folder, "log", "--oneline", "--no-color", mergeBase+"..HEAD")
	if err != nil {
		return relayproto.WorktreeDiffResult{}, err
	}
	statText, patchText := stat.Stdout, patch.Stdout
	truncated := stat.Truncated || patch.Truncated
	if mode == relayproto.DiffLive {
		more, err := h.untracked(ctx, folder, relayproto.MaxDiffStatBytes-len(statText), relayproto.MaxDiffPatchBytes-len(patchText))
		if err != nil {
			return relayproto.WorktreeDiffResult{}, err
		}
		statText = joinDiff(statText, more.stat)
		patchText = joinDiff(patchText, more.patch)
		truncated = truncated || more.truncated
	}
	statText, statCut := cutText(statText, relayproto.MaxDiffStatBytes)
	patchText, patchCut := cutText(patchText, relayproto.MaxDiffPatchBytes)
	commits := []string{}
	if log != "" {
		commits = strings.Split(log, "\n")
	}
	return relayproto.WorktreeDiffResult{Stat: statText, Patch: patchText, Truncated: truncated || statCut || patchCut, Commits: commits}, nil
}

// diffFormat is the format of every diff the node computes, the same as the app's (see internal/modules/tasks/.../git/diff.go):
// its flags override the user's git configuration, so the master reads plain headers and the contents git writes.
var diffFormat = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/", "--submodule=short", "-l0"}

// diffCommand is the git command line of a diff in diffFormat, with extra arguments after the format. core.quotePath=false keeps
// the non-ASCII paths unquoted.
func diffCommand(extra ...string) []string {
	args := []string{"-c", "core.quotePath=false", "-c", "diff.suppressBlankEmpty=false", "diff"}
	args = append(args, diffFormat...)
	return append(args, extra...)
}

// diffArgs is the git diff of a mode against mergeBase. A live diff compares the working tree with the merge base; a
// committed one compares the committed tip of the branch.
func diffArgs(mode relayproto.DiffMode, mergeBase string, extra ...string) []string {
	args := diffCommand(extra...)
	args = append(args, mergeBase)
	if mode == relayproto.DiffCommitted {
		args = append(args, "HEAD")
	}
	return args
}

// joinDiff appends more to diff, starting it on a new line when diff does not end with one, so the last line of one
// output never runs into the first line of the next.
func joinDiff(diff string, more string) string {
	if more == "" {
		return diff
	}
	if diff != "" && !strings.HasSuffix(diff, "\n") {
		diff += "\n"
	}
	return diff + more
}

// untrackedDiff is the diffstat and the patch of the new files of a worktree, and whether some of them were left out.
type untrackedDiff struct {
	stat      string
	patch     string
	truncated bool
}

// untrackedFile is the answer for one new file: its stat and patch, a reason it was left out, or a sign that the byte
// budget ran out at it.
type untrackedFile struct {
	stat  string
	patch string
	skip  string
	cut   bool
}

// untracked returns the diffstat and the patch of the new files of the worktree, which git diff does not show. Each file
// is compared with /dev/null. The listing, the number of files, the size of each file and the bytes of both outputs are
// bounded: a file that cannot be shown is left out with the reason git gave, which is logged, and only a failure of git
// itself fails the diff.
func (h *GitHandler) untracked(ctx context.Context, folder string, statBudget int, patchBudget int) (untrackedDiff, error) {
	listing, err := gitBounded(ctx, h.limits.GitTimeout, folder, maxUntrackedListBytes, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return untrackedDiff{}, err
	}
	var out untrackedDiff
	names := strings.Split(listing.Stdout, "\x00")
	if listing.Truncated {
		// The last name of a cut listing may be partial, so it is left out with the rest of the list.
		names = names[:len(names)-1]
		out.truncated = true
	} else if listing.Code != 0 {
		return untrackedDiff{}, &gitFailure{args: "ls-files --others", code: listing.Code, stderr: listing.Stderr}
	}
	listed := 0
	for _, name := range names {
		if name == "" {
			continue
		}
		if strings.HasSuffix(name, "/") {
			// git lists a nested repository as a folder. Its files are another repository's, so it is one line of the stat.
			out.stat = joinDiff(out.stat, fmt.Sprintf(" %s | nested repository\n", name))
			continue
		}
		if listed == maxUntrackedFiles {
			out.truncated = true
			return out, nil
		}
		listed++
		statLeft := statBudget - len(out.stat)
		patchLeft := patchBudget - len(out.patch)
		if statLeft <= 0 || patchLeft <= 0 {
			out.truncated = true
			return out, nil
		}
		file, err := h.newFileDiff(ctx, folder, name, statLeft, patchLeft)
		if err != nil {
			return untrackedDiff{}, err
		}
		switch {
		case file.cut:
			out.truncated = true
			return out, nil
		case file.skip != "":
			h.logger.Warn("live diff left out an untracked file", "file", name, "reason", file.skip)
			out.truncated = true
		default:
			out.stat = joinDiff(out.stat, file.stat)
			out.patch = joinDiff(out.patch, file.patch)
		}
	}
	return out, nil
}

// newFileDiff diffs one new file against /dev/null within the bytes left. Anything that is not a regular file, a file
// over maxUntrackedFileBytes, and a file git cannot read is skipped with the reason.
func (h *GitHandler) newFileDiff(ctx context.Context, folder string, name string, statLeft int, patchLeft int) (untrackedFile, error) {
	timeout := h.limits.GitTimeout
	info, err := os.Lstat(filepath.Join(folder, filepath.FromSlash(name)))
	if err != nil {
		return untrackedFile{skip: err.Error()}, nil
	}
	if !info.Mode().IsRegular() {
		return untrackedFile{skip: "it is not a regular file"}, nil
	}
	if info.Size() > maxUntrackedFileBytes {
		return untrackedFile{skip: fmt.Sprintf("it is larger than %d bytes", maxUntrackedFileBytes)}, nil
	}
	stat, err := gitBounded(ctx, timeout, folder, statLeft, append(diffCommand("--no-index", "--stat"), "--", "/dev/null", name)...)
	if err != nil {
		return untrackedFile{}, err
	}
	if stat.Truncated {
		return untrackedFile{cut: true}, nil
	}
	if reason := noIndexFailure(stat); reason != "" {
		return untrackedFile{skip: reason}, nil
	}
	patch, err := gitBounded(ctx, timeout, folder, patchLeft, append(diffCommand("--no-index"), "--", "/dev/null", name)...)
	if err != nil {
		return untrackedFile{}, err
	}
	if patch.Truncated {
		return untrackedFile{cut: true}, nil
	}
	if reason := noIndexFailure(patch); reason != "" {
		return untrackedFile{skip: reason}, nil
	}
	return untrackedFile{stat: stat.Stdout, patch: patch.Stdout}, nil
}

// noIndexFailure returns why a diff --no-index of one file did not run, or "" when it did. Git exits 1 when the files
// differ, which is the answer; it exits 1 with a message on stderr when it could not read a file, and with another code
// when it failed. Only the first is an answer.
func noIndexFailure(out gitOutput) string {
	if out.Code == 0 || (out.Code == 1 && out.Stderr == "") {
		return ""
	}
	if out.Stderr != "" {
		return out.Stderr
	}
	return fmt.Sprintf("git exited with %d", out.Code)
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
