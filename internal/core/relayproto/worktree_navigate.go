package relayproto

import (
	"context"
	"net/http"
)

// The code navigation routes of a task worktree on a node: the candidates of a go-to-definition and the files an import
// resolves to. The node resolves both from its own files, so a task on a node is navigated as a local one. They are additive
// to the protocol version the handshake requires, so neither changes ProtocolVersion. A node built before them answers 404
// with no JSON body, which IsRouteMissing reports, and the master tells the user the node needs updating.
//
// References are not a route of their own: the master reads them through the content search route, with the whole-word flag.
const (
	// GitWorktreeDefinitionsPath lists the declarations whose name is exactly the query, ranked for the file the query comes from.
	GitWorktreeDefinitionsPath string = GitBasePath + "/worktree/definitions"
	// GitWorktreeImportsPath lists the files the import statement on one line of the worktree resolves to.
	GitWorktreeImportsPath string = GitBasePath + "/worktree/imports"
)

// Limits of the navigation routes. The definition limit matches the local navigation, so a remote task shows the same
// candidates a local one does.
const (
	// MaxDefinitionResults is the largest number of candidates a definition answer carries.
	MaxDefinitionResults int = MaxSymbolResults
	// MaxImportTargets is the largest number of files one import answer carries.
	MaxImportTargets int = 50
)

// WorktreeDefinitionsRequest asks for the candidates of Name in the worktree at Path. File is the `/`-separated path of the
// file the name was clicked in, relative to the worktree, and may be empty; the node ranks the candidates for it.
type WorktreeDefinitionsRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
	File string `json:"file,omitempty"`
}

// WorktreeDefinition is one candidate: the declaration, its `/`-separated path relative to the worktree, its 1-based line and
// the rank the node gave it for the asking file (same_file, imported, same_language or other).
type WorktreeDefinition struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Rank string `json:"rank"`
}

// WorktreeDefinitionsResult lists the candidates, best first. Truncated is set when candidates beyond MaxDefinitionResults
// were dropped.
type WorktreeDefinitionsResult struct {
	Definitions []WorktreeDefinition `json:"definitions"`
	Truncated   bool                 `json:"truncated"`
}

// WorktreeImportsRequest asks for the files the import statement that starts on Line of File resolves to. File is relative to
// the worktree.
type WorktreeImportsRequest struct {
	Path string `json:"path"`
	File string `json:"file"`
	Line int    `json:"line"`
}

// WorktreeLocation is a file of the worktree and a 1-based line of it, with `/` separators.
type WorktreeLocation struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// WorktreeImportsResult lists the files an import resolves to. An external dependency resolves to none, not to an error.
// Truncated is set when files beyond MaxImportTargets were dropped.
type WorktreeImportsResult struct {
	Targets   []WorktreeLocation `json:"targets"`
	Truncated bool               `json:"truncated"`
}

// WorktreeDefinitions asks the node for the candidates of in.Name in a task worktree.
func WorktreeDefinitions(ctx context.Context, client *http.Client, baseURL string, in WorktreeDefinitionsRequest) (WorktreeDefinitionsResult, error) {
	var out WorktreeDefinitionsResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeDefinitionsPath, in, &out, maxListAnswerBytes); err != nil {
		return WorktreeDefinitionsResult{}, err
	}
	return out, nil
}

// WorktreeImports asks the node for the files the import on in.Line of a task worktree resolves to.
func WorktreeImports(ctx context.Context, client *http.Client, baseURL string, in WorktreeImportsRequest) (WorktreeImportsResult, error) {
	var out WorktreeImportsResult
	if err := postJSONLimit(ctx, client, baseURL, GitWorktreeImportsPath, in, &out, maxListAnswerBytes); err != nil {
		return WorktreeImportsResult{}, err
	}
	return out, nil
}
