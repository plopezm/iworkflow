package relayproto

import (
	"context"
	"net/http"
)

const (
	// GitWorktreeDiffPath returns the diff of a task worktree on the node: what the task changed against the base the
	// node recorded when it created the worktree (see DiffMode).
	GitWorktreeDiffPath string = GitBasePath + "/worktree/diff"

	// MaxDiffPatchBytes is the largest patch a node answers. A longer diff is cut at a whole rune and flagged Truncated,
	// the same limit the master applies to a local diff.
	MaxDiffPatchBytes int = 1 << 20

	// MaxDiffStatBytes is the largest diffstat a node answers; a longer one is cut the same way.
	MaxDiffStatBytes int = 256 << 10

	// maxDiffAnswerBytes bounds a diff answer a master reads. The JSON escaping of a patch can grow it several times, so
	// the bound is the escaped size of the largest answer a node sends, not the patch size.
	maxDiffAnswerBytes int64 = 8 << 20
)

// DiffMode selects what a worktree diff covers.
type DiffMode string

const (
	// DiffLive is the commits of the task branch plus the uncommitted changes and the new untracked files.
	DiffLive DiffMode = "live"

	// DiffCommitted is only the commits of the task branch: uncommitted and untracked changes are left out.
	DiffCommitted DiffMode = "committed"
)

// WorktreeDiffRequest asks for the diff of the worktree at Path, a workspace-relative forward-slash path.
type WorktreeDiffRequest struct {
	Path string   `json:"path"`
	Mode DiffMode `json:"mode"`
}

// WorktreeDiffResult is the diff of a worktree. Truncated is set when the node cut the patch or the stat.
type WorktreeDiffResult struct {
	Stat      string   `json:"stat"`
	Patch     string   `json:"patch"`
	Truncated bool     `json:"truncated"`
	Commits   []string `json:"commits"`
}

// WorktreeDiff asks the node for the diff of one of its task worktrees.
func WorktreeDiff(ctx context.Context, client *http.Client, baseURL string, in WorktreeDiffRequest) (WorktreeDiffResult, error) {
	var out WorktreeDiffResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeDiffPath, in, &out, maxDiffAnswerBytes); err != nil {
		return WorktreeDiffResult{}, err
	}
	return out, nil
}
