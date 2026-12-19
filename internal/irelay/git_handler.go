package irelay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"iworkflow/internal/core/relayproto"
)

const (
	// cacheDirName is the folder under a root that holds the cache repositories and the uploads being received.
	// No worktree may be created inside it.
	cacheDirName  string = "relay-cache"
	incomingName  string = "incoming"
	cacheSuffix   string = ".git"
	bundleSuffix  string = ".bundle"
	maxRequestLen int64  = 64 << 10
)

// GitHandler serves the code transfer routes of a node. It receives bundles into one cache repository per repo key,
// and creates, reports and removes task worktrees from them. It never contacts origin and never pushes, and git runs
// without credentials or prompts. Every path goes through Roots. Git work is serialized: one master drives a node, and
// ref updates of its caches must not race.
type GitHandler struct {
	roots Roots
	gitMu sync.Mutex
}

// NewGitHandler returns the handler for the roots the node may work inside.
func NewGitHandler(roots Roots) *GitHandler {
	return &GitHandler{roots: roots}
}

// Mount registers the git routes on mux. Each route requires the protocol version the handshake requires.
func (h *GitHandler) Mount(mux *http.ServeMux) {
	mux.Handle("POST "+relayproto.GitBundlePath, relayproto.RequireVersion(http.HandlerFunc(h.receiveBundle)))
	mux.Handle("POST "+relayproto.GitWorktreeCreatePath, relayproto.RequireVersion(http.HandlerFunc(h.createWorktree)))
	mux.Handle("POST "+relayproto.GitWorktreeExistsPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeExists)))
	mux.Handle("POST "+relayproto.GitWorktreeRemovePath, relayproto.RequireVersion(http.HandlerFunc(h.removeWorktree)))
}

func (h *GitHandler) receiveBundle(w http.ResponseWriter, r *http.Request) {
	result, err := h.receive(r)
	respond(w, result, err)
}

// receive streams the bundle to a temporary file, verifies it against the cache and imports the ref it names. The
// bundle is never held in memory: git reads it from disk.
func (h *GitHandler) receive(r *http.Request) (relayproto.BundleResult, error) {
	header, err := relayproto.ReadBundleFrame(r.Body)
	if err != nil {
		return relayproto.BundleResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the bundle header is malformed: %v", err)
	}
	if err := validateRepoKey(header.Repo); err != nil {
		return relayproto.BundleResult{}, err
	}
	if err := validateSourceRef(r.Context(), header.Ref); err != nil {
		return relayproto.BundleResult{}, err
	}
	cacheDir, err := h.cacheDir(header.Repo)
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	incoming, err := h.createIncoming()
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	name := incoming.Name()
	defer func() {
		_ = os.Remove(name) //nolint:errcheck // best-effort removal of our own upload file
	}()
	if _, err := io.Copy(incoming, r.Body); err != nil {
		_ = incoming.Close() //nolint:errcheck // the copy already failed; the close error adds nothing
		return relayproto.BundleResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the bundle upload was interrupted: %v", err)
	}
	if err := incoming.Close(); err != nil {
		return relayproto.BundleResult{}, fmt.Errorf("close the upload file: %w", err)
	}

	h.gitMu.Lock()
	defer h.gitMu.Unlock()
	ctx := r.Context()
	if err := initCache(ctx, cacheDir); err != nil {
		return relayproto.BundleResult{}, err
	}
	if err := verifyBundle(ctx, cacheDir, name); err != nil {
		return relayproto.BundleResult{}, err
	}
	dst := transferredRef(header.Repo, header.Ref)
	if _, err := runGit(ctx, cacheDir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", name, "+"+header.Ref+":"+dst); err != nil {
		return relayproto.BundleResult{}, fetchFailure(header.Ref, err)
	}
	sha, err := runGit(ctx, cacheDir, "rev-parse", "--verify", dst+"^{commit}")
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	return relayproto.BundleResult{Repo: header.Repo, Ref: header.Ref, Sha: sha}, nil
}

func (h *GitHandler) createWorktree(w http.ResponseWriter, r *http.Request) {
	result, err := h.create(r)
	respond(w, result, err)
}

// create makes a task worktree and its branch from a transferred ref. Every check runs before git does.
func (h *GitHandler) create(r *http.Request) (relayproto.CreateWorktreeResult, error) {
	var req relayproto.CreateWorktreeRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if err := validateRepoKey(req.Repo); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if err := validateTaskBranch(r.Context(), req.Branch); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if err := validateSourceRef(r.Context(), req.BaseRef); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	target, err := h.worktreeTarget(req.Path)
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	cacheDir, err := h.cacheDir(req.Repo)
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}

	h.gitMu.Lock()
	defer h.gitMu.Unlock()
	ctx := r.Context()
	if _, err := os.Lstat(target); err == nil {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeWorktreeExists, "%s already exists", req.Path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return relayproto.CreateWorktreeResult{}, fmt.Errorf("inspect %s: %w", req.Path, err)
	}
	if !isDir(cacheDir) {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeBaseNotTransferred, "no bundle was received for repo %q", req.Repo)
	}
	base := transferredRef(req.Repo, req.BaseRef)
	hasBase, err := refExists(ctx, cacheDir, base)
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if !hasBase {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeBaseNotTransferred, "%s was not transferred for repo %q", req.BaseRef, req.Repo)
	}
	hasBranch, err := refExists(ctx, cacheDir, branchRef(req.Branch))
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if hasBranch {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeBranchExists, "branch %s already exists", req.Branch)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return relayproto.CreateWorktreeResult{}, fmt.Errorf("create the parent of %s: %w", req.Path, err)
	}
	if _, err := runGit(ctx, cacheDir, "worktree", "add", "--no-track", "-b", req.Branch, target, base); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	head, err := runGit(ctx, cacheDir, "rev-parse", "--verify", branchRef(req.Branch)+"^{commit}")
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	return relayproto.CreateWorktreeResult{Path: req.Path, Branch: req.Branch, Head: head}, nil
}

func (h *GitHandler) worktreeExists(w http.ResponseWriter, r *http.Request) {
	var req relayproto.WorktreeExistsRequest
	if err := decodeRequest(r, &req); err != nil {
		respond(w, nil, err)
		return
	}
	target, err := h.worktreeTarget(req.Path)
	if err != nil {
		respond(w, nil, err)
		return
	}
	// A worktree always has a .git entry, file or folder, so its presence is what makes a folder a worktree here.
	_, statErr := os.Lstat(filepath.Join(target, ".git"))
	switch {
	case statErr == nil:
		respond(w, relayproto.WorktreeExistsResult{Exists: true}, nil)
	case errors.Is(statErr, fs.ErrNotExist):
		respond(w, relayproto.WorktreeExistsResult{Exists: false}, nil)
	default:
		respond(w, nil, fmt.Errorf("inspect %s: %w", req.Path, statErr))
	}
}

func (h *GitHandler) removeWorktree(w http.ResponseWriter, r *http.Request) {
	if err := h.remove(r); err != nil {
		writeFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// remove deletes the worktree folder through git, which refuses a folder that is not a registered worktree or that
// holds uncommitted work, then drops the stale registrations and the task branch. Nothing already gone is an error.
func (h *GitHandler) remove(r *http.Request) error {
	var req relayproto.RemoveWorktreeRequest
	if err := decodeRequest(r, &req); err != nil {
		return err
	}
	if err := validateRepoKey(req.Repo); err != nil {
		return err
	}
	if err := validateTaskBranch(r.Context(), req.Branch); err != nil {
		return err
	}
	target, err := h.worktreeTarget(req.Path)
	if err != nil {
		return err
	}
	cacheDir, err := h.cacheDir(req.Repo)
	if err != nil {
		return err
	}

	h.gitMu.Lock()
	defer h.gitMu.Unlock()
	ctx := r.Context()
	cached := isDir(cacheDir)
	_, statErr := os.Lstat(target)
	present := statErr == nil
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("inspect %s: %w", req.Path, statErr)
	}
	if present {
		if !cached {
			return newAPIError(http.StatusConflict, relayproto.CodeWorktreeRemoveRefused, "%s is not a worktree: no cache holds it", req.Path)
		}
		if _, err := runGit(ctx, cacheDir, "worktree", "remove", target); err != nil {
			return removeFailure(req.Path, err)
		}
	}
	if !cached {
		return nil
	}
	if _, err := runGit(ctx, cacheDir, "worktree", "prune"); err != nil {
		return err
	}
	hasBranch, err := refExists(ctx, cacheDir, branchRef(req.Branch))
	if err != nil {
		return err
	}
	if hasBranch {
		if _, err := runGit(ctx, cacheDir, "branch", "-D", req.Branch); err != nil {
			return err
		}
	}
	return nil
}

// cacheDir is the cache repository of one repo key, resolved through the roots.
func (h *GitHandler) cacheDir(repo string) (string, error) {
	dir, err := h.roots.Resolve(path.Join(cacheDirName, repo+cacheSuffix))
	if err != nil {
		return "", mapResolveError(err)
	}
	return dir, nil
}

// worktreeTarget resolves the folder of a worktree. The root itself is never a worktree, and the cache folder is
// reserved for the node: a worktree there could be mistaken for a repository.
func (h *GitHandler) worktreeTarget(rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the worktree path must name a folder inside a root")
	}
	target, err := h.roots.Resolve(rel)
	if err != nil {
		return "", mapResolveError(err)
	}
	cacheHome, err := h.roots.Resolve(cacheDirName)
	if err != nil {
		return "", mapResolveError(err)
	}
	if within(cacheHome, target) {
		return "", newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%s is inside the node cache, which is reserved", rel)
	}
	return target, nil
}

// createIncoming makes the temporary file that receives one upload, inside the cache folder.
func (h *GitHandler) createIncoming() (*os.File, error) {
	dir, err := h.roots.Resolve(path.Join(cacheDirName, incomingName))
	if err != nil {
		return nil, mapResolveError(err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create the upload folder: %w", err)
	}
	file, err := os.CreateTemp(dir, "upload-*"+bundleSuffix)
	if err != nil {
		return nil, fmt.Errorf("create the upload file: %w", err)
	}
	return file, nil
}

// initCache creates the bare cache repository on first use. It has no remote and no credentials.
func initCache(ctx context.Context, dir string) error {
	if isDir(dir) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return fmt.Errorf("create the cache folder: %w", err)
	}
	if _, err := runGit(ctx, "", "init", "--bare", "--quiet", dir); err != nil {
		return err
	}
	return nil
}

// verifyBundle checks the bundle against the objects the cache already has. A bundle built on history the node lacks
// is refused with missing_prerequisites, which is how the master learns to send the full history.
func verifyBundle(ctx context.Context, repo string, file string) error {
	_, err := runGit(ctx, repo, "bundle", "verify", file)
	if err == nil {
		return nil
	}
	var failure *gitFailure
	if !errors.As(err, &failure) {
		return err
	}
	if strings.Contains(strings.ToLower(failure.stderr), "prerequisite") {
		return newAPIError(http.StatusConflict, relayproto.CodeMissingPrerequisites,
			"the node lacks commits the bundle builds on; send the full history: %s", failure.stderr)
	}
	return newAPIError(http.StatusUnprocessableEntity, relayproto.CodeBundleInvalid, "the bundle does not verify: %s", failure.stderr)
}

// fetchFailure maps a failed import of a ref out of a verified bundle.
func fetchFailure(ref string, err error) error {
	var failure *gitFailure
	if errors.As(err, &failure) && strings.Contains(failure.stderr, "couldn't find remote ref") {
		return newAPIError(http.StatusUnprocessableEntity, relayproto.CodeBundleInvalid, "the bundle does not carry %s", ref)
	}
	return err
}

// removeFailure maps a refused worktree removal: git would not delete a folder it does not know or one with work.
func removeFailure(rel string, err error) error {
	var failure *gitFailure
	if errors.As(err, &failure) {
		return newAPIError(http.StatusConflict, relayproto.CodeWorktreeRemoveRefused, "git refused to remove %s: %s", rel, failure.stderr)
	}
	return err
}

// validateTaskBranch refuses every branch the node does not create for a task, before any git command runs.
func validateTaskBranch(ctx context.Context, branch string) error {
	if !isTaskBranch(branch) {
		return newAPIError(http.StatusBadRequest, relayproto.CodeNotTaskBranch,
			"branch %q is not a task branch; only iwf/... and legacy pi/... branches are created or removed", branch)
	}
	return checkRefFormat(ctx, branchRef(branch))
}

func decodeRequest(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestLen))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "malformed request: %v", err)
	}
	return nil
}

// mapResolveError turns a path the roots refuse into the status the master expects.
func mapResolveError(err error) error {
	switch {
	case errors.Is(err, ErrInvalidPath):
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%v", err)
	case errors.Is(err, ErrOutsideRoots):
		return newAPIError(http.StatusForbidden, relayproto.CodeOutsideRoots, "%v", err)
	}
	return err
}

func isDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir()
}

// respond writes body as the 200 answer, or the refusal of err.
func respond(w http.ResponseWriter, body any, err error) {
	if err != nil {
		writeFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body) //nolint:errcheck // the peer may be gone
}

// writeFailure answers an error with its refusal, or 500 when it is not one the protocol names.
func writeFailure(w http.ResponseWriter, err error) {
	var refusal *apiError
	if errors.As(err, &refusal) {
		relayproto.WriteError(w, refusal.status, refusal.code, refusal.message)
		return
	}
	relayproto.WriteError(w, http.StatusInternalServerError, relayproto.CodeInternal, err.Error())
}
