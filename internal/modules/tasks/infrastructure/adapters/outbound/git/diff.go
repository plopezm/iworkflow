package git

import (
	"context"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/modules/tasks/domain/models"
)

// maxPatchBytes is the largest patch returned to the client. Longer patches are cut and marked.
const maxPatchBytes = 1024 * 1024

// diffFormat is the format of every diff the app reads. Its flags override the user's git configuration (colours, external and
// textconv filters, renames, prefixes), so the headers and the contents are the same on every machine. The bot's review reads the
// headers, so they must be plain.
var diffFormat = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/", "--submodule=short", "-l0"}

// diffArgs is the git command line of a diff in diffFormat, with extra arguments after the format. core.quotePath=false keeps
// the non-ASCII paths unquoted; git still quotes a path with a control character, a quote or a backslash.
func diffArgs(extra ...string) []string {
	args := []string{"-c", "core.quotePath=false", "-c", "diff.suppressBlankEmpty=false", "diff"}
	args = append(args, diffFormat...)
	return append(args, extra...)
}

// buildDiff runs the diff of spec with its stat, and `git log --oneline --no-color logRange`.
func buildDiff(ctx context.Context, repo string, spec string, logRange string) (models.TaskDiff, error) {
	stat, err := git(ctx, repo, diffArgs("--stat", spec)...)
	if err != nil {
		return models.TaskDiff{}, err
	}
	patch, err := git(ctx, repo, diffArgs(spec)...)
	if err != nil {
		return models.TaskDiff{}, err
	}
	log, err := git(ctx, repo, "log", "--oneline", "--no-color", logRange)
	if err != nil {
		return models.TaskDiff{}, err
	}
	return truncateDiff(stat, patch, splitLines(log)), nil
}

// truncateDiff cuts the patch at maxPatchBytes, on a character boundary, and records whether it cut.
func truncateDiff(stat string, patch string, commits []string) models.TaskDiff {
	truncated := len(patch) > maxPatchBytes
	if truncated {
		cut := maxPatchBytes
		for cut > 0 && !utf8.RuneStart(patch[cut]) {
			cut--
		}
		patch = patch[:cut]
	}
	return models.TaskDiff{Stat: stat, Patch: patch, Truncated: truncated, Commits: commits}
}

// DiffLive is the diff of a worktree against the merge base with baseBranch: the commits of the branch,
// the uncommitted changes and the new untracked files. It reads the worktree and does not touch the
// index the agent uses.
func (a *WorktreeAdapter) DiffLive(ctx context.Context, worktree string, baseBranch string) (models.TaskDiff, error) {
	if err := checkRefArgument(baseBranch); err != nil {
		return models.TaskDiff{}, err
	}
	mergeBase, err := git(ctx, worktree, "merge-base", baseBranch, "HEAD")
	if err != nil {
		return models.TaskDiff{}, err
	}
	stat, err := git(ctx, worktree, diffArgs("--stat", mergeBase)...)
	if err != nil {
		return models.TaskDiff{}, err
	}
	patch, err := git(ctx, worktree, diffArgs(mergeBase)...)
	if err != nil {
		return models.TaskDiff{}, err
	}
	untracked, err := git(ctx, worktree, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return models.TaskDiff{}, err
	}
	for _, file := range strings.Split(untracked, "\x00") {
		if file == "" {
			continue
		}
		// git() trims its output: the line break that separates the sections is restored here.
		if stat != "" {
			stat += "\n"
		}
		if patch != "" {
			patch += "\n"
		}
		filePatch, err := untrackedPatch(ctx, worktree, file, nil)
		if err != nil {
			return models.TaskDiff{}, err
		}
		fileStat, err := untrackedPatch(ctx, worktree, file, []string{"--stat"})
		if err != nil {
			return models.TaskDiff{}, err
		}
		patch += filePatch
		stat += fileStat
	}
	log, err := git(ctx, worktree, "log", "--oneline", "--no-color", mergeBase+"..HEAD")
	if err != nil {
		return models.TaskDiff{}, err
	}
	return truncateDiff(stat, patch, splitLines(log)), nil
}

// DiffCommitted is the diff of the commits of a worktree against the merge base with baseBranch. Unlike
// DiffLive it leaves out the uncommitted changes and the untracked files.
func (a *WorktreeAdapter) DiffCommitted(ctx context.Context, worktree string, baseBranch string) (models.TaskDiff, error) {
	if err := checkRefArgument(baseBranch); err != nil {
		return models.TaskDiff{}, err
	}
	mergeBase, err := git(ctx, worktree, "merge-base", baseBranch, "HEAD")
	if err != nil {
		return models.TaskDiff{}, err
	}
	return buildDiff(ctx, worktree, mergeBase+"..HEAD", mergeBase+"..HEAD")
}

// untrackedPatch is the diff of a file that is not tracked, as if it were added. `git diff --no-index`
// exits with 1 when the files differ, so its exit status is not an error: only its output is used.
func untrackedPatch(ctx context.Context, worktree string, file string, extra []string) (string, error) {
	args := append(diffArgs(append([]string{"--no-index"}, extra...)...), "--", "/dev/null", file)
	out, err := runRaw(ctx, worktree, args...)
	if err != nil {
		return "", err
	}
	return out.stdout, nil
}
