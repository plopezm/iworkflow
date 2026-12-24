package relayproto

import (
	"context"
	"net/http"
)

// The read routes of a task worktree on a node (S5, S12, S13): the master's file viewer, editor baseline, git panel,
// `@` file suggestions, content search and image viewer of a remote task read the worktree through them. Every route
// is additive to the protocol version the handshake requires, so none of them changes ProtocolVersion. Every path is
// workspace-relative with forward slashes, whatever the OS of the node; the node confines each one to the worktree.
const (
	// GitWorktreeReadPath reads one UTF-8 text file of the worktree, capped at MaxReadFileBytes.
	GitWorktreeReadPath string = GitBasePath + "/worktree/read"
	// GitWorktreeBasePath reads the HEAD content of one file of the worktree, or reports that git does not know it.
	GitWorktreeBasePath string = GitBasePath + "/worktree/base"
	// GitWorktreeChangesPath lists the paths of the worktree that differ from HEAD, as git status reports them.
	GitWorktreeChangesPath string = GitBasePath + "/worktree/changes"
	// GitWorktreeFilesPath lists the files of the worktree that git does not ignore.
	GitWorktreeFilesPath string = GitBasePath + "/worktree/files"
	// GitWorktreeSearchPath searches the text of the files of the worktree, under the search limits.
	GitWorktreeSearchPath string = GitBasePath + "/worktree/search"
	// GitWorktreeImagePath reads one image file of the worktree, capped at MaxReadImageBytes, or only checks it.
	GitWorktreeImagePath string = GitBasePath + "/worktree/image"
)

// Refusal codes of the read routes. They join the codes of git.go and mean the same on every OS.
const (
	CodeNotFound     ErrorCode = "not_found"
	CodeNotAFile     ErrorCode = "not_a_file"
	CodeFileTooLarge ErrorCode = "file_too_large"
	CodeNotText      ErrorCode = "not_text"
)

// Limits of the read routes. They match the local project tree, so a remote task shows the same files a local one does.
const (
	// MaxReadFileBytes is the largest file the node reads or serves as text, and the largest HEAD content it returns.
	MaxReadFileBytes int64 = 2 << 20
	// MaxReadImageBytes is the largest image the node serves.
	MaxReadImageBytes int64 = 20 << 20
	// MaxSearchFileBytes is the largest file a content search reads; bigger files are skipped, as ripgrep does.
	MaxSearchFileBytes int64 = 1 << 20
	// MaxSearchTotalBytes bounds what one content search reads in all: the search stops and reports Truncated past it.
	MaxSearchTotalBytes int64 = 256 << 20
	// MaxSearchFiles is the number of files a search reports; the rest are dropped and Truncated is set.
	MaxSearchFiles int = 500
	// MaxSearchMatchesPerFile is the number of matches a search keeps per file; the rest only count.
	MaxSearchMatchesPerFile int = 100
	// MaxSearchSnippetBytes caps the line text kept per match.
	MaxSearchSnippetBytes int = 300
	// MaxWorktreeFiles is the largest listing the node answers. A worktree with more files is refused, not cut, unless the
	// master asks for the cut list with AllowTruncatedQuery.
	MaxWorktreeFiles int = 50000
)

// AllowTruncatedParam is the query parameter by which a master accepts a changes list cut at MaxWorktreeFiles. Without it
// the node refuses such a worktree: a master built before the Truncated field would read the cut list as the whole one.
// A query, not a body field, so a node that does not know it still reads the request (its body is decoded strictly).
const AllowTruncatedParam = "allow_truncated"

// AllowTruncatedQuery is the query string that asks for the cut changes list.
const AllowTruncatedQuery = AllowTruncatedParam + "=1"

// Answer limits the master reads with. Each covers its largest legal answer: JSON escapes up to six bytes a byte, and an
// image travels as base64.
const (
	maxFileAnswerBytes   int64 = 16 << 20
	maxImageAnswerBytes  int64 = 32 << 20
	maxListAnswerBytes   int64 = 16 << 20
	maxSearchAnswerBytes int64 = 32 << 20
)

// Wire names of a change kind, so the master maps them to its own kinds without relying on numbers.
const (
	ChangeModified   string = "modified"
	ChangeAdded      string = "added"
	ChangeUntracked  string = "untracked"
	ChangeDeleted    string = "deleted"
	ChangeRenamed    string = "renamed"
	ChangeConflicted string = "conflicted"
)

// WorktreePathRequest names one task worktree at Path, workspace-relative.
type WorktreePathRequest struct {
	Path string `json:"path"`
}

// WorktreeFileRequest asks for one file of the worktree at Path; File is relative to the worktree.
type WorktreeFileRequest struct {
	Path string `json:"path"`
	File string `json:"file"`
}

// WorktreeFileResult is the UTF-8 content of one file.
type WorktreeFileResult struct {
	Content string `json:"content"`
}

// WorktreeBaseResult is the HEAD content of one file. Found is false when git does not know the file.
type WorktreeBaseResult struct {
	Found   bool   `json:"found"`
	Content string `json:"content"`
}

// WorktreeImageRequest asks for one image of the worktree. CheckOnly asks the node to validate the file without sending
// its bytes.
type WorktreeImageRequest struct {
	Path      string `json:"path"`
	File      string `json:"file"`
	CheckOnly bool   `json:"check_only"`
}

// WorktreeImageResult is the bytes of one image; it is empty for a check.
type WorktreeImageResult struct {
	Content []byte `json:"content"`
}

// WorktreeFilesResult lists the files of the worktree, `/`-separated and sorted by path.
type WorktreeFilesResult struct {
	Files []string `json:"files"`
}

// WorktreeChange is one changed path of the worktree, with the same two flags git status gives: Staged when the index
// holds a change, Unstaged when the working tree differs from the index.
type WorktreeChange struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Staged   bool   `json:"staged"`
	Unstaged bool   `json:"unstaged"`
}

// WorktreeChangesResult lists the changed paths of the worktree. Truncated is set when the worktree has more changed paths
// than MaxWorktreeFiles: Changes then holds the first of them, and a client must not show the list as complete.
type WorktreeChangesResult struct {
	Changes   []WorktreeChange `json:"changes"`
	Truncated bool             `json:"truncated"`
}

// WorktreeSearchRequest is a content search of the worktree. Regex and the other flags mean what they mean in the
// local search.
type WorktreeSearchRequest struct {
	Path          string `json:"path"`
	Text          string `json:"text"`
	Regex         bool   `json:"regex"`
	CaseSensitive bool   `json:"case_sensitive"`
	WholeWord     bool   `json:"whole_word"`
}

// SearchMatch is one hit: a 1-based Line and Col, the Len of the hit in characters, and the text of the line.
type SearchMatch struct {
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Len     int    `json:"len"`
	Snippet string `json:"snippet"`
}

// SearchFile is a file with hits. Total counts every hit; Matches keeps at most MaxSearchMatchesPerFile.
type SearchFile struct {
	Path    string        `json:"path"`
	Total   int           `json:"total"`
	Matches []SearchMatch `json:"matches"`
}

// WorktreeSearchResult is the outcome of a search. Truncated is set when files or bytes beyond the limits were dropped.
type WorktreeSearchResult struct {
	Files     []SearchFile `json:"files"`
	Truncated bool         `json:"truncated"`
}

// WorktreeRead asks the node for one text file of a task worktree.
func WorktreeRead(ctx context.Context, client *http.Client, baseURL string, in WorktreeFileRequest) (WorktreeFileResult, error) {
	var out WorktreeFileResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeReadPath, in, &out, maxFileAnswerBytes); err != nil {
		return WorktreeFileResult{}, err
	}
	return out, nil
}

// WorktreeBase asks the node for the HEAD content of one file of a task worktree.
func WorktreeBase(ctx context.Context, client *http.Client, baseURL string, in WorktreeFileRequest) (WorktreeBaseResult, error) {
	var out WorktreeBaseResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeBasePath, in, &out, maxFileAnswerBytes); err != nil {
		return WorktreeBaseResult{}, err
	}
	return out, nil
}

// WorktreeChanges asks the node for the changed paths of a task worktree. A worktree with more changes than
// MaxWorktreeFiles is refused with CodeTooManyEntries: the answer is the whole list or nothing.
func WorktreeChanges(ctx context.Context, client *http.Client, baseURL string, in WorktreePathRequest) (WorktreeChangesResult, error) {
	return worktreeChanges(ctx, client, baseURL, GitWorktreeChangesPath, in)
}

// WorktreeChangesAllowingTruncated asks for the changed paths and accepts a list cut at MaxWorktreeFiles: the answer then
// holds the first changes and sets Truncated. Only a caller that reads Truncated and refuses or flags the cut list may use it.
func WorktreeChangesAllowingTruncated(ctx context.Context, client *http.Client, baseURL string, in WorktreePathRequest) (WorktreeChangesResult, error) {
	return worktreeChanges(ctx, client, baseURL, GitWorktreeChangesPath+"?"+AllowTruncatedQuery, in)
}

func worktreeChanges(ctx context.Context, client *http.Client, baseURL string, path string, in WorktreePathRequest) (WorktreeChangesResult, error) {
	var out WorktreeChangesResult
	if err := postJSONLimit(ctx, client, baseURL, path, in, &out, maxListAnswerBytes); err != nil {
		return WorktreeChangesResult{}, err
	}
	return out, nil
}

// WorktreeFiles asks the node for the files of a task worktree that git does not ignore.
func WorktreeFiles(ctx context.Context, client *http.Client, baseURL string, in WorktreePathRequest) (WorktreeFilesResult, error) {
	var out WorktreeFilesResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeFilesPath, in, &out, maxListAnswerBytes); err != nil {
		return WorktreeFilesResult{}, err
	}
	return out, nil
}

// WorktreeSearch asks the node to search the text of a task worktree.
func WorktreeSearch(ctx context.Context, client *http.Client, baseURL string, in WorktreeSearchRequest) (WorktreeSearchResult, error) {
	var out WorktreeSearchResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeSearchPath, in, &out, maxSearchAnswerBytes); err != nil {
		return WorktreeSearchResult{}, err
	}
	return out, nil
}

// WorktreeImage asks the node for one image of a task worktree, or only checks it when in.CheckOnly is set.
func WorktreeImage(ctx context.Context, client *http.Client, baseURL string, in WorktreeImageRequest) (WorktreeImageResult, error) {
	var out WorktreeImageResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeImagePath, in, &out, maxImageAnswerBytes); err != nil {
		return WorktreeImageResult{}, err
	}
	return out, nil
}
