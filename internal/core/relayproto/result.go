package relayproto

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
)

// The result sync of a task (S10) runs over these routes. A node commits the pending work of a task worktree, sends the
// task branch to the master as a bundle, and removes the worktree only when the master confirms the head it fetched.
// The node never receives credentials and never pushes; the master is the only client.
const (
	GitWorktreeCommitPath string = GitBasePath + "/worktree/commit"
	GitBranchBundlePath   string = GitBasePath + "/branch/bundle"

	// BranchHeadHeader is the response header of a branch bundle: the commit the bundle delivers as the branch head.
	BranchHeadHeader string = "X-Relay-Branch-Head"

	// MaxCommitMessageBytes bounds the commit message of a commit request.
	MaxCommitMessageBytes int = 4 << 10
)

// Refusals of the result sync. CodeHeadNotConfirmed: the branch is not at the commit the master confirmed, so the node
// keeps the worktree. CodeHeadMoved: the branch moved while the bundle was written, so the master retries.
// CodeBranchNotFound: the worktree has no branch to send. CodeWorktreeDirty: the worktree holds uncommitted work, so the node
// keeps it and the removal is retried after the work is committed.
const (
	CodeHeadNotConfirmed ErrorCode = "head_not_confirmed"
	CodeHeadMoved        ErrorCode = "head_moved"
	CodeBranchNotFound   ErrorCode = "branch_not_found"
	CodeWorktreeDirty    ErrorCode = "worktree_dirty"
)

var commitIDPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// IsCommitID reports whether s is a full object name, as git prints it: 40 hex digits (SHA-1) or 64 (SHA-256).
func IsCommitID(s string) bool {
	return commitIDPattern.MatchString(s)
}

// CommitWorktreeRequest makes one commit of every pending change of a task worktree on the node. Path is the
// workspace-relative folder of the worktree. Message is the commit message.
type CommitWorktreeRequest struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// CommitWorktreeResult says whether the node committed anything: false means nothing was pending.
type CommitWorktreeResult struct {
	Committed bool `json:"committed"`
}

// BranchBundleRequest asks for the bundle of the task branch checked out in the worktree at Path.
type BranchBundleRequest struct {
	Path string `json:"path"`
}

// BranchBundleResult is the answer to a branch bundle request. The bundle itself is written to the caller's writer;
// Head is the commit it delivers, which the caller must fetch and compare before it confirms the copy.
type BranchBundleResult struct {
	Head string
}

// CommitWorktree asks the node to commit the pending changes of a task worktree.
func CommitWorktree(ctx context.Context, client *http.Client, baseURL string, in CommitWorktreeRequest) (CommitWorktreeResult, error) {
	var out CommitWorktreeResult
	if err := postJSON(ctx, client, baseURL, GitWorktreeCommitPath, in, &out); err != nil {
		return CommitWorktreeResult{}, err
	}
	return out, nil
}

// DownloadBranch streams the bundle of the task branch of the node into dst and returns the head it names. A refusal of
// the node is a RemoteError; the bundle is only meaningful when the call succeeds.
func DownloadBranch(ctx context.Context, client *http.Client, baseURL string, in BranchBundleRequest, dst io.Writer) (BranchBundleResult, error) {
	payload, err := json.Marshal(in)
	if err != nil {
		return BranchBundleResult{}, fmt.Errorf("encode the request for %s: %w", GitBranchBundlePath, err)
	}
	req, err := newRequest(ctx, baseURL, GitBranchBundlePath, bytes.NewReader(payload))
	if err != nil {
		return BranchBundleResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(versionHeader, strconv.Itoa(ProtocolVersion))
	resp, err := client.Do(req)
	if err != nil {
		return BranchBundleResult{}, fmt.Errorf("relay request %s: %w", GitBranchBundlePath, err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	if resp.ProtoMajor != 2 {
		return BranchBundleResult{}, ErrNotHTTP2
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode > 299 {
		return BranchBundleResult{}, statusError(resp)
	}
	head := resp.Header.Get(BranchHeadHeader)
	if !IsCommitID(head) {
		return BranchBundleResult{}, fmt.Errorf("the node named no valid head for %s", GitBranchBundlePath)
	}
	if _, err := io.Copy(dst, resp.Body); err != nil {
		return BranchBundleResult{}, fmt.Errorf("receive the bundle of %s: %w", GitBranchBundlePath, err)
	}
	return BranchBundleResult{Head: head}, nil
}
