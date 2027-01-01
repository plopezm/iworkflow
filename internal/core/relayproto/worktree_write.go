package relayproto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
)

// The write and symbol routes of a task worktree on a node (S7, S8). Like the read routes they are additive to the
// protocol version the handshake requires, so neither changes ProtocolVersion. A node built before them has no such route:
// it answers 404 with no JSON body, which IsRouteMissing reports, and the master then tells the user the node needs
// updating instead of showing a generic failure.
const (
	// GitWorktreeWritePath overwrites one existing text file of the worktree when its content still matches the version the
	// editor loaded, and answers the conflict otherwise. It never creates a file.
	GitWorktreeWritePath string = GitBasePath + "/worktree/write"
	// GitWorktreeSymbolsPath searches the declarations of the worktree by approximate name.
	GitWorktreeSymbolsPath string = GitBasePath + "/worktree/symbols"
)

// Limits of the write and symbol routes. The symbol limits match the local search, so a remote task shows what a local one
// does.
const (
	// MaxWriteFileBytes is the largest content a write sends and the node stores: the same cap as a local save.
	MaxWriteFileBytes int64 = MaxReadFileBytes
	// MaxSymbolQueryLength is the longest symbol query, in characters, as the local search counts it.
	MaxSymbolQueryLength int = 200
	// MaxSymbolResults is the largest number of symbols a symbol search answers.
	MaxSymbolResults int = 100
)

// WorktreeWriteRequest overwrites the file File of the worktree at Path with Content. Version is the digest of the file the
// editor loaded (FileVersion); Overwrite, when set, is the digest of the file on disk the user chose to replace. The node
// checks them the way a local save does, before anything is written.
type WorktreeWriteRequest struct {
	Path      string `json:"path"`
	File      string `json:"file"`
	Content   string `json:"content"`
	Version   string `json:"version"`
	Overwrite string `json:"overwrite,omitempty"`
}

// WorktreeWriteResult reports the outcome of a write. Conflict is set when the file on disk is not the version the editor
// loaded and not the one the user chose to overwrite: nothing was written, and Version is the digest of the file on disk.
type WorktreeWriteResult struct {
	Conflict bool   `json:"conflict"`
	Version  string `json:"version,omitempty"`
}

// WorktreeSymbolsRequest asks for the declarations of the worktree at Path whose names approximately match Text, at most
// Limit of them.
type WorktreeSymbolsRequest struct {
	Path  string `json:"path"`
	Text  string `json:"text"`
	Limit int    `json:"limit"`
}

// WorktreeSymbol is one declaration: its name, its kind, its `/`-separated path relative to the worktree and its 1-based line.
type WorktreeSymbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

// WorktreeSymbolsResult lists the matching declarations, best match first.
type WorktreeSymbolsResult struct {
	Symbols []WorktreeSymbol `json:"symbols"`
}

// FileVersion is the digest of the bytes of a file, the version an editor loads and sends back with a save. It is the same
// digest the project_tree module computes for a local file, so a node and this PC agree on whether a file changed.
func FileVersion(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// WorktreeWrite asks the node to overwrite one existing text file of a task worktree, checked against in.Version.
func WorktreeWrite(ctx context.Context, client *http.Client, baseURL string, in WorktreeWriteRequest) (WorktreeWriteResult, error) {
	var out WorktreeWriteResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeWritePath, in, &out, maxListAnswerBytes); err != nil {
		return WorktreeWriteResult{}, err
	}
	return out, nil
}

// WorktreeSymbols asks the node for the declarations of a task worktree whose names approximately match in.Text.
func WorktreeSymbols(ctx context.Context, client *http.Client, baseURL string, in WorktreeSymbolsRequest) (WorktreeSymbolsResult, error) {
	var out WorktreeSymbolsResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeSymbolsPath, in, &out, maxListAnswerBytes); err != nil {
		return WorktreeSymbolsResult{}, err
	}
	return out, nil
}

// IsRouteMissing reports whether err is the answer of a node that does not serve the route: a 404 whose body is not a
// protocol refusal (a node without the route answers the router's plain 404). A refusal the node means, such as a missing
// file, carries its own code and is not a missing route.
func IsRouteMissing(err error) bool {
	var refusal *RemoteError
	return errors.As(err, &refusal) && refusal.Status == http.StatusNotFound && refusal.Code == CodeInternal
}
