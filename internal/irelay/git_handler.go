package irelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"iworkflow/internal/core/relayproto"
)

const (
	// cacheDirName is the folder under a root that holds the cache repositories and the uploads being received.
	// No worktree may be created inside it.
	cacheDirName  string = "relay-cache"
	incomingName  string = "incoming"
	incomingRel   string = cacheDirName + "/" + incomingName
	cacheSuffix   string = ".git"
	bundleSuffix  string = ".bundle"
	maxRequestLen int64  = 64 << 10

	// spaceFactor is how many bytes of free space an upload needs per declared byte: the upload file itself and about as
	// much again for the objects git writes when it imports the bundle.
	spaceFactor int64 = 2
)

// GitHandler serves the code transfer routes of a node. It receives bundles into one cache repository per repo key,
// and creates, reports and removes task worktrees from them. It never contacts origin and never pushes, and git runs
// without credentials or prompts. Every path goes through Roots. Git work is serialized per repo key: one cache runs
// one request at a time, and a hung command on one repo never holds up another.
type GitHandler struct {
	roots  Roots
	limits Limits
	logger *slog.Logger
	locks  repoLocks
	// freeSpace reports the free bytes of the folder an upload is written to; tests replace it to simulate a full disk.
	freeSpace func(dir string) (uint64, error)
	// copyBody moves an upload's bytes into its file; tests replace it to fail a write, as a full disk does.
	copyBody func(dst io.Writer, src io.Reader) (int64, error)
	// failpoint, when set, runs at named steps of a worktree create so tests can fail it after partial progress.
	failpoint func(step string) error
	// symbols answers the symbol route. Nil means the node does not serve the route.
	symbols SymbolIndex
	// navigator answers the definition and import routes. Nil means the node does not serve them.
	navigator Navigator
}

// NewGitHandler returns the handler for the roots the node may work inside, with the limits it enforces. Failures the
// master is not told about are logged to logger. The upload folder is swept of stale files when the handler starts.
func NewGitHandler(roots Roots, limits Limits, logger *slog.Logger) *GitHandler {
	if logger == nil {
		logger = slog.Default()
	}
	h := &GitHandler{roots: roots, limits: limits, logger: logger, freeSpace: freeSpaceOf, copyBody: io.Copy}
	h.sweepIncoming(time.Now())
	return h
}

// Mount registers the git routes on mux. Each route requires the protocol version the handshake requires.
func (h *GitHandler) Mount(mux *http.ServeMux) {
	mux.Handle("POST "+relayproto.GitBundlePath, relayproto.RequireVersion(http.HandlerFunc(h.receiveBundle)))
	mux.Handle("POST "+relayproto.GitWorktreeCreatePath, relayproto.RequireVersion(http.HandlerFunc(h.createWorktree)))
	mux.Handle("POST "+relayproto.GitWorktreeExistsPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeExists)))
	mux.Handle("POST "+relayproto.GitWorktreeRemovePath, relayproto.RequireVersion(http.HandlerFunc(h.removeWorktree)))
	mux.Handle("POST "+relayproto.GitWorktreeDiffPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeDiff)))
	mux.Handle("POST "+relayproto.GitWorktreeCommitPath, relayproto.RequireVersion(http.HandlerFunc(h.commitWorktreeRoute)))
	mux.Handle("POST "+relayproto.GitBranchBundlePath, relayproto.RequireVersion(http.HandlerFunc(h.branchBundle)))
	mux.Handle("POST "+relayproto.GitWorktreeTreePath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeTree)))
	mux.Handle("POST "+relayproto.GitWorktreeReadPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeRead)))
	mux.Handle("POST "+relayproto.GitWorktreeBasePath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeBase)))
	mux.Handle("POST "+relayproto.GitWorktreeChangesPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeChanges)))
	mux.Handle("POST "+relayproto.GitWorktreeFilesPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeFiles)))
	mux.Handle("POST "+relayproto.GitWorktreeSearchPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeSearch)))
	mux.Handle("POST "+relayproto.GitWorktreeImagePath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeImage)))
	mux.Handle("POST "+relayproto.GitWorktreeWritePath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeWrite)))
	if h.symbols != nil {
		mux.Handle("POST "+relayproto.GitWorktreeSymbolsPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeSymbols)))
	}
	if h.navigator != nil {
		mux.Handle("POST "+relayproto.GitWorktreeDefinitionsPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeDefinitions)))
		mux.Handle("POST "+relayproto.GitWorktreeImportsPath, relayproto.RequireVersion(http.HandlerFunc(h.worktreeImports)))
	}
}

func (h *GitHandler) receiveBundle(w http.ResponseWriter, r *http.Request) {
	result, err := h.receive(w, r)
	h.answer(w, r, result, err)
}

// receive streams the bundle to a temporary file, verifies it against the cache and imports the ref it names. The
// bundle is never held in memory: git reads it from disk. The upload is cut when it goes silent for longer than
// UploadIdle, refused when it passes MaxBundleBytes, and refused before any byte is written when the root lacks room.
func (h *GitHandler) receive(w http.ResponseWriter, r *http.Request) (relayproto.BundleResult, error) {
	ctx := r.Context()
	counted := &readCounter{r: r.Body}
	body := &idleReader{r: counted, rc: http.NewResponseController(w), idle: h.limits.UploadIdle}
	header, err := relayproto.ReadBundleFrame(body)
	if err != nil {
		return relayproto.BundleResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the bundle header is malformed: %v", err).withCause(err)
	}
	if err := validateRepoKey(header.Repo); err != nil {
		return relayproto.BundleResult{}, err
	}
	if err := h.validateSourceRef(ctx, header.Ref); err != nil {
		return relayproto.BundleResult{}, err
	}
	cacheDir, err := h.cacheDir(header.Repo)
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	declared := declaredSize(header, r.ContentLength, counted.read)
	if declared > h.limits.MaxBundleBytes {
		return relayproto.BundleResult{}, bundleTooLarge(h.limits.MaxBundleBytes)
	}
	h.sweepIncoming(time.Now())
	incoming, dir, err := h.createIncoming()
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	name := incoming.Name()
	defer func() {
		_ = os.Remove(name) //nolint:errcheck // best-effort removal of our own upload file
	}()
	if err := h.checkSpace(dir, declared); err != nil {
		_ = incoming.Close() //nolint:errcheck // the refusal is what the master gets; the close error adds nothing
		return relayproto.BundleResult{}, err
	}
	// A declared size is the exact length of the body, so no more than that is copied and the body is then checked for
	// its end. Without one, a byte past the cap is copied on purpose: it is what tells an oversized body from one that is
	// exactly at the cap.
	source := io.LimitReader(body, h.limits.MaxBundleBytes+1)
	if header.Size > 0 {
		source = io.LimitReader(body, header.Size)
	}
	written, err := h.copyBody(incoming, source)
	if err == nil && header.Size > 0 {
		err = checkDeclaredBody(body, header.Size, written)
	}
	body.stop()
	if errors.Is(err, errSizeMismatch) {
		_ = incoming.Close() //nolint:errcheck // the refusal is what the master gets; the close error adds nothing
		return relayproto.BundleResult{}, sizeMismatch(header.Size)
	}
	if err != nil {
		_ = incoming.Close() //nolint:errcheck // the copy already failed; the close error adds nothing
		if isDiskFull(err) {
			// The deferred removal drops the partial file: a full disk must not leave the bytes it did take.
			return relayproto.BundleResult{}, newAPIError(http.StatusInsufficientStorage, relayproto.CodeInsufficientSpace, "the node has too little free space for this bundle").withCause(err)
		}
		return relayproto.BundleResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the bundle upload was interrupted").withCause(err)
	}
	if written > h.limits.MaxBundleBytes {
		_ = incoming.Close() //nolint:errcheck // the refusal is what the master gets; the close error adds nothing
		return relayproto.BundleResult{}, bundleTooLarge(h.limits.MaxBundleBytes)
	}
	if err := incoming.Close(); err != nil {
		return relayproto.BundleResult{}, fmt.Errorf("close the upload file: %w", err)
	}

	release, err := h.locks.acquire(ctx, header.Repo)
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	defer release()
	if err := h.initCache(ctx, cacheDir); err != nil {
		return relayproto.BundleResult{}, err
	}
	if err := h.verifyBundle(ctx, cacheDir, name); err != nil {
		return relayproto.BundleResult{}, err
	}
	dst := transferredRef(header.Repo, header.Ref)
	if _, err := runGit(ctx, h.limits.TransferTimeout, cacheDir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", name, "+"+header.Ref+":"+dst); err != nil {
		return relayproto.BundleResult{}, fetchFailure(header.Ref, err)
	}
	sha, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "rev-parse", "--verify", dst+"^{commit}")
	if err != nil {
		return relayproto.BundleResult{}, err
	}
	return relayproto.BundleResult{Repo: header.Repo, Ref: header.Ref, Sha: sha}, nil
}

func (h *GitHandler) createWorktree(w http.ResponseWriter, r *http.Request) {
	result, err := h.create(r)
	h.answer(w, r, result, err)
}

// create makes a task worktree and its branch from a transferred ref, and is idempotent: when the worktree of this
// branch already sits at the path, that worktree is the answer. Every check runs before git does. When git fails after
// it started, the call removes what it created, so a retry starts clean.
func (h *GitHandler) create(r *http.Request) (relayproto.CreateWorktreeResult, error) {
	ctx := r.Context()
	var req relayproto.CreateWorktreeRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if err := validateRepoKey(req.Repo); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if err := h.validateTaskBranch(ctx, req.Branch); err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if err := h.validateSourceRef(ctx, req.BaseRef); err != nil {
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

	release, err := h.locks.acquire(ctx, req.Repo)
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	defer release()
	if isDir(cacheDir) {
		// A registration whose folder is gone is stale: pruning it first makes the path free for this call.
		if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "worktree", "prune"); err != nil {
			return relayproto.CreateWorktreeResult{}, err
		}
	}
	registered, found, err := h.registeredWorktree(ctx, cacheDir, target)
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if found {
		if registered.branch == req.Branch && isWorktreeFolder(target) {
			head, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "rev-parse", "--verify", branchRef(req.Branch)+"^{commit}")
			if err != nil {
				return relayproto.CreateWorktreeResult{}, err
			}
			return relayproto.CreateWorktreeResult{Path: req.Path, Branch: req.Branch, Head: head}, nil
		}
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeWorktreeExists,
			"%s is already a worktree of another branch", req.Path)
	}
	if _, err := os.Lstat(target); err == nil {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeWorktreeExists, "%s already exists", req.Path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return relayproto.CreateWorktreeResult{}, fmt.Errorf("inspect %s: %w", req.Path, err)
	}
	if !isDir(cacheDir) {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeBaseNotTransferred, "no bundle was received for repo %q", req.Repo)
	}
	base := transferredRef(req.Repo, req.BaseRef)
	hasBase, err := h.refExists(ctx, cacheDir, base)
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if !hasBase {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeBaseNotTransferred, "%s was not transferred for repo %q", req.BaseRef, req.Repo)
	}
	hasBranch, err := h.refExists(ctx, cacheDir, branchRef(req.Branch))
	if err != nil {
		return relayproto.CreateWorktreeResult{}, err
	}
	if hasBranch {
		return relayproto.CreateWorktreeResult{}, newAPIError(http.StatusConflict, relayproto.CodeBranchExists, "branch %s already exists", req.Branch)
	}

	created := missingFolders(filepath.Dir(target))
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return relayproto.CreateWorktreeResult{}, fmt.Errorf("create the parent of %s: %w", req.Path, err)
	}
	rollback := func(cause error) (relayproto.CreateWorktreeResult, error) {
		h.rollbackCreate(ctx, cacheDir, target, req.Branch, created)
		return relayproto.CreateWorktreeResult{}, cause
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "worktree", "add", "--no-track", "-b", req.Branch, target, base); err != nil {
		return rollback(err)
	}
	if err := h.recordBase(ctx, cacheDir, req.Branch, base); err != nil {
		return rollback(err)
	}
	if err := h.hook("added"); err != nil {
		return rollback(err)
	}
	head, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "rev-parse", "--verify", branchRef(req.Branch)+"^{commit}")
	if err != nil {
		return rollback(err)
	}
	return relayproto.CreateWorktreeResult{Path: req.Path, Branch: req.Branch, Head: head}, nil
}

// hook runs the failpoint of a step, when a test set one.
func (h *GitHandler) hook(step string) error {
	if h.failpoint == nil {
		return nil
	}
	return h.failpoint(step)
}

// rollbackCreate undoes a create that failed after it started: the worktree folder, its registration, the task branch
// and the parent folders this call created. Nothing of this list existed before the call, so each removal is ours.
// It runs even when the request was cancelled, so it is not bound to the request's context.
func (h *GitHandler) rollbackCreate(ctx context.Context, cacheDir string, target string, branch string, created []string) {
	ctx = context.WithoutCancel(ctx)
	if err := os.RemoveAll(target); err != nil {
		h.logger.Error("roll back a worktree folder", "path", target, "err", err)
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "worktree", "prune"); err != nil {
		h.logger.Error("roll back a worktree registration", "branch", branch, "err", err)
	}
	hasBranch, err := h.refExists(ctx, cacheDir, branchRef(branch))
	if err != nil {
		h.logger.Error("roll back a task branch", "branch", branch, "err", err)
	} else if hasBranch {
		if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "branch", "-D", branch); err != nil {
			h.logger.Error("roll back a task branch", "branch", branch, "err", err)
		}
	}
	for i := len(created) - 1; i >= 0; i-- {
		if err := os.Remove(created[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			h.logger.Error("roll back a parent folder", "path", created[i], "err", err)
		}
	}
}

func (h *GitHandler) worktreeExists(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req relayproto.WorktreeExistsRequest
	if err := decodeRequest(r, &req); err != nil {
		h.answer(w, r, nil, err)
		return
	}
	if req.Repo == "" {
		h.existsByPath(w, r, req.Path)
		return
	}
	if err := validateRepoKey(req.Repo); err != nil {
		h.answer(w, r, nil, err)
		return
	}
	target, err := h.worktreeTarget(req.Path)
	if err != nil {
		h.answer(w, r, nil, err)
		return
	}
	cacheDir, err := h.cacheDir(req.Repo)
	if err != nil {
		h.answer(w, r, nil, err)
		return
	}
	if !isDir(cacheDir) {
		h.answer(w, r, relayproto.WorktreeExistsResult{Exists: false}, nil)
		return
	}
	release, err := h.locks.acquire(ctx, req.Repo)
	if err != nil {
		h.answer(w, r, nil, err)
		return
	}
	defer release()
	_, found, err := h.registeredWorktree(ctx, cacheDir, target)
	h.answer(w, r, relayproto.WorktreeExistsResult{Exists: found && isWorktreeFolder(target)}, err)
}

// existsByPath answers an exists request that names no repository, as a master does after a restart. A folder is a
// worktree of the node when its .git entry is a file whose gitdir is a registration of the node cache: a plain clone has
// a .git folder, and a worktree of another repository is registered under that repository, not under the cache.
func (h *GitHandler) existsByPath(w http.ResponseWriter, r *http.Request, rel string) {
	target, err := h.worktreeTarget(rel)
	if err != nil {
		h.answer(w, r, nil, err)
		return
	}
	data, err := os.ReadFile(filepath.Join(target, ".git")) //nolint:gosec // target is resolved inside an allowed root
	if err != nil {
		h.answer(w, r, relayproto.WorktreeExistsResult{Exists: false}, nil)
		return
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		h.answer(w, r, relayproto.WorktreeExistsResult{Exists: false}, nil)
		return
	}
	exists, err := h.cacheRegistration(target, strings.TrimSpace(gitdir))
	h.answer(w, r, relayproto.WorktreeExistsResult{Exists: exists}, err)
}

// cacheRegistration reports whether gitdir, the gitdir a worktree's .git file names, is a worktree registration inside the
// node cache: <cache>/<key>.git/worktrees/<name>. A relative gitdir is relative to the worktree folder, as git reads it.
// Both sides are compared with their symbolic links evaluated, so a cache reached through a link still matches. A
// registration whose cache or folder is missing does not exist.
func (h *GitHandler) cacheRegistration(target string, gitdir string) (bool, error) {
	cacheHome, err := h.roots.Resolve(cacheDirName)
	if err != nil {
		return false, mapResolveError(err)
	}
	realCache, err := filepath.EvalSymlinks(cacheHome)
	if err != nil {
		return false, nil
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(target, filepath.FromSlash(gitdir))
	}
	realGitdir, err := filepath.EvalSymlinks(gitdir)
	if err != nil {
		return false, nil
	}
	rel, err := filepath.Rel(realCache, realGitdir)
	if err != nil || filepath.IsAbs(rel) {
		return false, nil
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	return len(parts) == 3 && strings.HasSuffix(parts[0], cacheSuffix) && parts[1] == "worktrees" && parts[2] != "" && parts[2] != "..", nil
}

// commitWorktreeRoute is the commit route. A branch the node no longer has is not committed to: a commit on the unborn HEAD of
// its worktree would start a new root commit and name it after the branch, and the master would copy history that does not
// come from the base. Such a worktree commits nothing and answers committed: false; the removal then decides on the worktree
// itself (see remove). Every other request goes to commitWorktree unchanged.
func (h *GitHandler) commitWorktreeRoute(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// One byte past the cap tells a body over the cap apart from one that is exactly at it. A body that fails while it is read
	// is refused as unreadable, and one over the cap as too large: neither reaches commitWorktree as a truncated body.
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestLen+1))
	if err != nil {
		h.fail(w, r, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the request body could not be read").withCause(err))
		return
	}
	if int64(len(raw)) > maxRequestLen {
		h.fail(w, r, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeInvalidRequest, "the request is larger than the node accepts (%d bytes)", maxRequestLen))
		return
	}
	// The body is given back to commitWorktree, which decodes it as it always did.
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var req relayproto.CommitWorktreeRequest
	if json.Unmarshal(raw, &req) == nil {
		folder, branch, taskErr := h.taskWorktree(ctx, req.Path)
		if taskErr == nil {
			found, refErr := h.refExists(ctx, folder, branchRef(branch))
			if refErr == nil && !found {
				h.answer(w, r, relayproto.CommitWorktreeResult{Committed: false}, nil)
				return
			}
		}
	}
	h.commitWorktree(w, r)
}

func (h *GitHandler) removeWorktree(w http.ResponseWriter, r *http.Request) {
	err := h.remove(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// remove deletes the worktree folder through git, which refuses a folder that is not a registered worktree or that
// holds uncommitted work, then drops the stale registrations and the task branch. Nothing already gone is an error.
func (h *GitHandler) remove(r *http.Request) error {
	ctx := r.Context()
	var req relayproto.RemoveWorktreeRequest
	if err := decodeRequest(r, &req); err != nil {
		return err
	}
	if err := validateRepoKey(req.Repo); err != nil {
		return err
	}
	if err := h.validateTaskBranch(ctx, req.Branch); err != nil {
		return err
	}
	if req.ConfirmedHead != "" && !relayproto.IsCommitID(req.ConfirmedHead) {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the confirmed head is not a commit id")
	}
	target, err := h.worktreeTarget(req.Path)
	if err != nil {
		return err
	}
	cacheDir, err := h.cacheDir(req.Repo)
	if err != nil {
		return err
	}

	release, err := h.locks.acquire(ctx, req.Repo)
	if err != nil {
		return err
	}
	defer release()
	cached := isDir(cacheDir)
	_, statErr := os.Lstat(target)
	present := statErr == nil
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("inspect %s: %w", req.Path, statErr)
	}
	// With the branch gone there is no branch head to confirm. The confirmed commit must then still be in this cache, and the
	// worktree is checked against it instead of against git status (see worktreeChanged).
	branchGone := false
	if cached && req.ConfirmedHead != "" {
		found, err := h.refExists(ctx, cacheDir, branchRef(req.Branch))
		if err != nil {
			return err
		}
		if found {
			if err := h.confirmHead(ctx, cacheDir, req.Branch, req.ConfirmedHead); err != nil {
				return err
			}
		} else {
			branchGone = true
			if err := h.requireCommit(ctx, cacheDir, req.Branch, req.ConfirmedHead); err != nil {
				return err
			}
		}
	}
	if present {
		if !cached {
			return newAPIError(http.StatusConflict, relayproto.CodeWorktreeRemoveRefused, "%s is not a worktree: no cache holds it", req.Path)
		}
		// The confirmed head covers only the commits. Work the node holds outside them (an edit after the commit, a new file)
		// is kept: the removal waits for the next commit and the master retries. Only a registered worktree of this cache is
		// checked; any other folder is left to git, which refuses it as it always has.
		_, found, err := h.registeredWorktree(ctx, cacheDir, target)
		if err != nil {
			return err
		}
		// git refuses a worktree whose branch is gone: its unborn HEAD reads every file as new. The check above has compared the
		// worktree with the confirmed commit, so a removal forced after it loses nothing that the commit does not hold.
		forced := false
		if found && isWorktreeFolder(target) {
			dirty, err := h.worktreeChanged(ctx, target, branchGone, req.ConfirmedHead)
			if err != nil {
				return err
			}
			if dirty {
				return newAPIError(http.StatusConflict, relayproto.CodeWorktreeDirty, "%s has uncommitted changes; the node keeps it until they are committed", req.Path)
			}
			forced = branchGone
		}
		removeArgs := []string{"worktree", "remove", target}
		if forced {
			removeArgs = []string{"worktree", "remove", "--force", target}
		}
		if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, removeArgs...); err != nil {
			return removeFailure(req.Path, err)
		}
	}
	if !cached {
		return nil
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "worktree", "prune"); err != nil {
		return err
	}
	hasBranch, err := h.refExists(ctx, cacheDir, branchRef(req.Branch))
	if err != nil {
		return err
	}
	if hasBranch {
		if _, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "branch", "-D", req.Branch); err != nil {
			return err
		}
	}
	return nil
}

// worktreeEntry is one worktree git lists for a cache: its folder and the branch it has checked out, empty when detached.
type worktreeEntry struct {
	path   string
	branch string
}

// registeredWorktree looks up target among the worktrees git registers for the cache. The caller holds the repo lock.
func (h *GitHandler) registeredWorktree(ctx context.Context, cacheDir string, target string) (worktreeEntry, bool, error) {
	if !isDir(cacheDir) {
		return worktreeEntry{}, false, nil
	}
	out, err := runGit(ctx, h.limits.GitTimeout, cacheDir, "worktree", "list", "--porcelain")
	if err != nil {
		return worktreeEntry{}, false, err
	}
	for _, entry := range parseWorktrees(out) {
		if samePath(entry.path, target) {
			return entry, true, nil
		}
	}
	return worktreeEntry{}, false, nil
}

// parseWorktrees reads the porcelain listing of git worktree list: blocks of "worktree <path>" with optional
// "branch refs/heads/<name>" lines, separated by blank lines.
func parseWorktrees(listing string) []worktreeEntry {
	var entries []worktreeEntry
	var current *worktreeEntry
	for _, line := range strings.Split(listing, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			entries = append(entries, worktreeEntry{path: strings.TrimPrefix(line, "worktree ")})
			current = &entries[len(entries)-1]
		case strings.HasPrefix(line, "branch ") && current != nil:
			current.branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		}
	}
	return entries
}

// samePath compares two OS paths. Windows paths are compared without case, as the file system does.
func samePath(a string, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// isWorktreeFolder reports whether dir holds the .git entry every worktree has, file or folder.
func isWorktreeFolder(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// missingFolders lists the folders from dir up to the first one that exists, outermost first. Creating exactly these
// folders is what a create does, so a rollback removes exactly these.
func missingFolders(dir string) []string {
	var missing []string
	for !isDir(dir) {
		missing = append([]string{dir}, missing...)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return missing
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

// createIncoming makes the temporary file that receives one upload, inside the cache folder. It returns the file and
// the folder that holds it.
func (h *GitHandler) createIncoming() (*os.File, string, error) {
	dir, err := h.roots.Resolve(incomingRel)
	if err != nil {
		return nil, "", mapResolveError(err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, "", fmt.Errorf("create the upload folder: %w", err)
	}
	file, err := os.CreateTemp(dir, uploadPattern)
	if err != nil {
		return nil, "", fmt.Errorf("create the upload file: %w", err)
	}
	return file, dir, nil
}

// initCache creates the bare cache repository on first use. It has no remote and no credentials.
func (h *GitHandler) initCache(ctx context.Context, dir string) error {
	if isDir(dir) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return fmt.Errorf("create the cache folder: %w", err)
	}
	if _, err := runGit(ctx, h.limits.GitTimeout, "", "init", "--bare", "--quiet", dir); err != nil {
		return err
	}
	return nil
}

// verifyBundle checks the bundle against the objects the cache already has. A bundle built on history the node lacks
// is refused with missing_prerequisites, which is how the master learns to send the full history. git's own message
// stays in the node log; the master gets the code and a short sentence.
func (h *GitHandler) verifyBundle(ctx context.Context, repo string, file string) error {
	_, err := runGit(ctx, h.limits.TransferTimeout, repo, "bundle", "verify", file)
	if err == nil {
		return nil
	}
	var failure *gitFailure
	if !errors.As(err, &failure) {
		return err
	}
	if strings.Contains(strings.ToLower(failure.stderr), "prerequisite") {
		return newAPIError(http.StatusConflict, relayproto.CodeMissingPrerequisites,
			"the node lacks commits the bundle builds on; send the full history").withCause(failure)
	}
	return newAPIError(http.StatusUnprocessableEntity, relayproto.CodeBundleInvalid, "the bundle does not verify").withCause(failure)
}

// fetchFailure maps a failed import of a ref out of a verified bundle.
func fetchFailure(ref string, err error) error {
	var failure *gitFailure
	if errors.As(err, &failure) && strings.Contains(failure.stderr, "couldn't find remote ref") {
		return newAPIError(http.StatusUnprocessableEntity, relayproto.CodeBundleInvalid, "the bundle does not carry %s", ref).withCause(failure)
	}
	return err
}

// removeFailure maps a refused worktree removal: git would not delete a folder it does not know or one with work.
func removeFailure(rel string, err error) error {
	var failure *gitFailure
	if errors.As(err, &failure) {
		return newAPIError(http.StatusConflict, relayproto.CodeWorktreeRemoveRefused,
			"git refused to remove %s: it is not a clean worktree of this node", rel).withCause(failure)
	}
	return err
}

// bundleTooLarge refuses an upload over the cap.
func bundleTooLarge(limit int64) *apiError {
	return newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeBundleTooLarge, "the bundle is larger than the node accepts (%d bytes)", limit)
}

// validateTaskBranch refuses every branch the node does not create for a task, before any git command runs.
func (h *GitHandler) validateTaskBranch(ctx context.Context, branch string) error {
	if !isTaskBranch(branch) {
		return newAPIError(http.StatusBadRequest, relayproto.CodeNotTaskBranch,
			"branch %q is not a task branch; only iwf/... and legacy pi/... branches are created or removed", branch)
	}
	return h.checkRefFormat(ctx, branchRef(branch))
}

func decodeRequest(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestLen))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "malformed request: %v", err).withCause(err)
	}
	return nil
}

// mapResolveError turns a path the roots refuse into the status the master expects. The text the roots build holds
// absolute node paths, so it stays in the node log.
func mapResolveError(err error) error {
	switch {
	case errors.Is(err, ErrInvalidPath):
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the path is not a valid workspace path").withCause(err)
	case errors.Is(err, ErrOutsideRoots):
		return newAPIError(http.StatusForbidden, relayproto.CodeOutsideRoots, "the path is outside the node roots").withCause(err)
	}
	return err
}

func isDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir()
}

// answer writes body as the 200 answer, or the refusal of err.
func (h *GitHandler) answer(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body) //nolint:errcheck // the peer may be gone
}

// Route families name their log lines and their timeout text, so a log filter on "relay git" still finds the git routes and
// a terminal failure is not filed under them.
const (
	routeGit      string = "git"
	routeTerminal string = "terminal"
)

// fail answers err with its refusal. Anything the protocol does not name is logged in full on the node and answered
// with a generic internal error, so no git stderr and no absolute node path reaches the master.
func (h *GitHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	writeFailure(h.logger, routeGit, w, r, err)
}

// writeFailure answers err on a route of the given family: a refusal keeps its status and message, and anything else is
// logged in full and answered generically. The log lines read "relay <family> request refused", "relay <family> request
// failed" and "relay <family> command timed out".
func writeFailure(logger *slog.Logger, family string, w http.ResponseWriter, r *http.Request, err error) {
	var refusal *apiError
	if errors.As(err, &refusal) {
		if refusal.cause != nil {
			logger.Warn("relay "+family+" request refused", "route", r.URL.Path, "code", refusal.code, "cause", refusal.cause.Error())
		}
		relayproto.WriteError(w, refusal.status, refusal.code, refusal.message)
		return
	}
	var timeout *gitTimeoutError
	if errors.As(err, &timeout) {
		logger.Error("relay "+family+" command timed out", "route", r.URL.Path, "err", err.Error())
		relayproto.WriteError(w, http.StatusGatewayTimeout, relayproto.CodeGitTimeout, "a "+family+" command ran past its time limit; try again")
		return
	}
	logger.Error("relay "+family+" request failed", "route", r.URL.Path, "err", err.Error())
	relayproto.WriteError(w, http.StatusInternalServerError, relayproto.CodeInternal, "the node could not complete the request; see the node log")
}

// requireCommit refuses a removal of a worktree whose branch is gone unless the confirmed commit is in this cache: the
// worktree can only be checked against a commit the node holds.
func (h *GitHandler) requireCommit(ctx context.Context, cacheDir string, branch string, confirmed string) error {
	_, code, err := gitExit(ctx, h.limits.GitTimeout, cacheDir, "cat-file", "-e", confirmed+"^{commit}")
	if err != nil {
		return err
	}
	if code != 0 {
		return newAPIError(http.StatusConflict, relayproto.CodeHeadNotConfirmed, "the branch %s is gone and the confirmed commit is not in this node; the worktree is kept", branch)
	}
	return nil
}

// worktreeChanged reports whether the worktree holds work a removal would lose. With its branch gone the worktree is checked
// against the confirmed commit: git status reads every file of an unborn HEAD as new, so it cannot tell a clean worktree from
// a dirty one there.
func (h *GitHandler) worktreeChanged(ctx context.Context, folder string, branchGone bool, confirmed string) (bool, error) {
	if !branchGone {
		return h.worktreeDirty(ctx, folder)
	}
	for _, args := range [][]string{{"diff", "--quiet", confirmed}, {"diff", "--cached", "--quiet", confirmed}} {
		_, code, err := gitExit(ctx, h.limits.GitTimeout, folder, args...)
		if err != nil {
			return false, err
		}
		switch code {
		case 0:
		case 1:
			return true, nil
		default:
			return false, fmt.Errorf("compare the worktree with %s: git exited %d", confirmed, code)
		}
	}
	untracked, err := runGit(ctx, h.limits.GitTimeout, folder, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return false, err
	}
	return untracked != "", nil
}
