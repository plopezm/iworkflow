package relayproto

import (
	"context"
	"net/http"
)

const (
	// GitWorktreeTreePath lists one folder of a task worktree on the node: the file tree of the task (S5). It is additive
	// to the protocol version the handshake requires, so it does not change ProtocolVersion.
	GitWorktreeTreePath string = GitBasePath + "/worktree/tree"

	// MaxTreeEntries is the largest folder a node lists. A folder with more entries is refused with CodeTooManyEntries
	// rather than cut, so the master never shows a partial folder as if it were complete.
	MaxTreeEntries int = 2000

	// maxTreeAnswerBytes bounds a listing a master reads: MaxTreeEntries entries with long, escaped names fit well under it.
	maxTreeAnswerBytes int64 = 4 << 20
)

// WorktreeTreeRequest asks for one folder of the task worktree at Path. Both are workspace-relative with forward slashes:
// Path is the worktree, Dir the folder inside it, empty for the worktree root.
type WorktreeTreeRequest struct {
	Path string `json:"path"`
	Dir  string `json:"dir"`
}

// TreeEntry is one child of a listed folder. Path is relative to the worktree, with forward slashes, whatever the OS of the
// node. Directory tells a folder from a file.
type TreeEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
}

// WorktreeTreeResult is one listed folder: directories first, then files, both sorted without case.
type WorktreeTreeResult struct {
	Entries []TreeEntry `json:"entries"`
}

// WorktreeTree asks the node for one folder of one of its task worktrees.
func WorktreeTree(ctx context.Context, client *http.Client, baseURL string, in WorktreeTreeRequest) (WorktreeTreeResult, error) {
	var out WorktreeTreeResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeTreePath, in, &out, maxTreeAnswerBytes); err != nil {
		return WorktreeTreeResult{}, err
	}
	return out, nil
}
