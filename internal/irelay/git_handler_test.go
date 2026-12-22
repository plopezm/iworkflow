package irelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitCmd builds a git command in dir with a fixed identity, so the tests never depend on the host's configuration.
func gitCmd(dir string, args ...string) *exec.Cmd {
	full := append([]string{"-c", "user.name=irelay-test", "-c", "user.email=irelay-test@example.invalid", "-c", "init.defaultBranch=main"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	return cmd
}

// gitRun runs git in dir and fails the test when git fails. It returns the trimmed output.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitCmd(dir, args...).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// gitOK reports whether git exits zero in dir.
func gitOK(dir string, args ...string) bool {
	return gitCmd(dir, args...).Run() == nil
}

// newMasterRepo creates the master's repository on a branch main, with no commit yet.
func newMasterRepo(t *testing.T) string {
	t.Helper()
	repo := realDir(t)
	gitRun(t, repo, "init", "-q", "-b", "main")
	return repo
}

// commitFile writes content to name in repo, commits it and returns the new HEAD.
func commitFile(t *testing.T, repo string, name string, content string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(repo, filepath.FromSlash(name))), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(repo, filepath.FromSlash(name)), []byte(content), 0o600))
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "commit "+name)
	return gitRun(t, repo, "rev-parse", "HEAD")
}

// bundleOf returns the bytes of a bundle of ref that leaves out the commits the receiver already has.
func bundleOf(t *testing.T, repo string, ref string, have ...string) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "master.bundle")
	args := []string{"bundle", "create", file, ref}
	for _, sha := range have {
		args = append(args, "^"+sha)
	}
	gitRun(t, repo, args...)
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	return data
}

// bundlePrerequisites returns the commits a bundle needs the receiver to have, as its header lists them.
func bundlePrerequisites(data []byte) []string {
	var prerequisites []string
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			break
		}
		if rest, ok := strings.CutPrefix(line, "-"); ok {
			prerequisites = append(prerequisites, strings.Fields(rest)[0])
		}
	}
	return prerequisites
}

// gitNode is a node that works inside its own root, reached by a master client pinned to it.
type gitNode struct {
	url    string
	root   string
	client *http.Client
}

func startGitNode(t *testing.T) gitNode {
	t.Helper()
	return startGitNodeWith(t, DefaultLimits())
}

// startGitNodeWith is startGitNode with the given limits.
func startGitNodeWith(t *testing.T, limits Limits) gitNode {
	t.Helper()
	return startGitNodeLogged(t, limits, discardLogger())
}

// startGitNodeLogged is startGitNodeWith logging to logger, so a test can read what the node logged.
func startGitNodeLogged(t *testing.T, limits Limits, logger *slog.Logger) gitNode {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	root := realDir(t)
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	url, _ := startNodeWithLogger(t, node, master.Fingerprint, roots, limits, NewEventHub(discardLogger()), logger)
	return gitNode{url: url, root: root, client: relayproto.NewClient(master, node.Fingerprint)}
}

// cache is the node's cache repository for a repo key, as the handler names it.
func (n gitNode) cache(repo string) string {
	return filepath.Join(n.root, cacheDirName, repo+cacheSuffix)
}

// worktree is the folder of a workspace-relative path on the node.
func (n gitNode) worktree(rel string) string {
	return filepath.Join(n.root, filepath.FromSlash(rel))
}

func (n gitNode) upload(repo string, ref string, data []byte) (relayproto.BundleResult, error) {
	return n.uploadFrom(context.Background(), repo, ref, bytes.NewReader(data))
}

// uploadFrom streams a bundle read from body, so a test controls the pace of the upload.
func (n gitNode) uploadFrom(ctx context.Context, repo string, ref string, body io.Reader) (relayproto.BundleResult, error) {
	return relayproto.UploadBundle(ctx, n.client, n.url, relayproto.BundleHeader{Repo: repo, Ref: ref}, body)
}

func (n gitNode) create(repo string, branch string, path string) (relayproto.CreateWorktreeResult, error) {
	return relayproto.CreateWorktree(context.Background(), n.client, n.url, relayproto.CreateWorktreeRequest{
		Repo: repo, BaseRef: "refs/heads/main", Branch: branch, Path: path,
	})
}

func (n gitNode) exists(repo string, path string) (bool, error) {
	return relayproto.WorktreeExists(context.Background(), n.client, n.url, repo, path)
}

func (n gitNode) remove(repo string, path string, branch string) error {
	return relayproto.RemoveWorktree(context.Background(), n.client, n.url, relayproto.RemoveWorktreeRequest{Repo: repo, Path: path, Branch: branch})
}

// currentVersion is the protocol version header of this build, for the requests that must pass the version check.
func currentVersion() string {
	return strconv.Itoa(relayproto.ProtocolVersion)
}

// rawPost sends body to path with the given protocol version header ("" sends none) and returns the status and the
// refusal the node wrote, when there is one.
func (n gitNode) rawPost(t *testing.T, path string, version string, body []byte) (int, relayproto.ErrorResponse) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, n.url+path, bytes.NewReader(body))
	require.NoError(t, err)
	if version != "" {
		req.Header.Set("Relay-Protocol-Version", version)
	}
	resp, err := n.client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck // read-only body
	var answer relayproto.ErrorResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&answer) //nolint:errcheck // a 2xx answer has no refusal to read
	return resp.StatusCode, answer
}

// requireRefusal asserts that err is the node's refusal with the given status and protocol code.
func requireRefusal(t *testing.T, err error, status int, code relayproto.ErrorCode) {
	t.Helper()
	var remote *relayproto.RemoteError
	require.ErrorAs(t, err, &remote, "want a refusal, got %v", err)
	assert.Equal(t, status, remote.Status)
	assert.Equal(t, code, remote.Code, remote.Message)
}

// assertFolderEmpty asserts that dir holds nothing, which proves a refused request wrote nothing outside its root.
func assertFolderEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func frameOf(t *testing.T, header relayproto.BundleHeader) []byte {
	t.Helper()
	frame, err := relayproto.EncodeBundleFrame(header)
	require.NoError(t, err)
	return frame
}

// directPost calls one route method without a listener, so a test can reach the handler's failure points. It returns
// the recorded answer.
func directPost(t *testing.T, route http.HandlerFunc, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	route(rec, req)
	return rec
}

// incomingFolder is the folder under root where uploads are written.
func incomingFolder(root string) string {
	return filepath.Join(root, cacheDirName, incomingName)
}

// requireNoUploads asserts that no upload file is left under root, whether or not the upload folder exists yet.
func requireNoUploads(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(incomingFolder(root))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	require.NoError(t, err)
	assert.Empty(t, entries, "a refused upload leaves no file behind")
}

// registeredWorktrees lists the task worktree folders git knows in the cache. The bare cache itself is not one.
func registeredWorktrees(t *testing.T, cache string) []string {
	t.Helper()
	var paths []string
	for _, line := range strings.Split(gitRun(t, cache, "worktree", "list", "--porcelain"), "\n") {
		rest, ok := strings.CutPrefix(line, "worktree ")
		if ok && filepath.Clean(rest) != filepath.Clean(cache) {
			paths = append(paths, rest)
		}
	}
	return paths
}

func TestGitRoundTripCreatesAndRemovesTheTaskWorktree(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	head := commitFile(t, master, "app/main.txt", "v1")
	const branch, path = "iwf/fix-login-1", "worktrees/demo/fix-login-1"

	uploaded, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	assert.Equal(t, head, uploaded.Sha)
	assert.True(t, gitOK(node.cache("proj"), "show-ref", "--verify", "--quiet", "refs/relay/proj/heads/main"), "the transferred ref is stored under the repo namespace")
	assert.Empty(t, gitRun(t, node.cache("proj"), "remote"), "the node cache never has a remote")

	created, err := node.create("proj", branch, path)
	require.NoError(t, err)
	assert.Equal(t, head, created.Head)
	exists, err := node.exists("proj", path)
	require.NoError(t, err)
	assert.True(t, exists)
	content, err := os.ReadFile(filepath.Join(node.worktree(path), "app", "main.txt"))
	require.NoError(t, err)
	assert.Equal(t, "v1", string(content))
	assert.True(t, gitOK(node.cache("proj"), "show-ref", "--verify", "--quiet", "refs/heads/"+branch), "the task branch lives in the cache")

	require.NoError(t, node.remove("proj", path, branch))
	exists, err = node.exists("proj", path)
	require.NoError(t, err)
	assert.False(t, exists)
	_, statErr := os.Stat(node.worktree(path))
	assert.ErrorIs(t, statErr, os.ErrNotExist)
	assert.False(t, gitOK(node.cache("proj"), "show-ref", "--verify", "--quiet", "refs/heads/"+branch), "the task branch is removed with the worktree")
	require.NoError(t, node.remove("proj", path, branch), "a retried removal finds nothing and succeeds")
}

func TestGitIncrementalBundleSendsOnlyTheNewObjects(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	first := commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)

	second := commitFile(t, master, "b.txt", "2")
	incremental := bundleOf(t, master, "refs/heads/main", first)
	full := bundleOf(t, master, "refs/heads/main")

	assert.Equal(t, []string{first}, bundlePrerequisites(incremental), "the incremental bundle builds on the commit the node has")
	assert.Empty(t, bundlePrerequisites(full))
	assert.Less(t, len(incremental), len(full), "the incremental bundle carries fewer objects than the full history")

	uploaded, err := node.upload("proj", "refs/heads/main", incremental)
	require.NoError(t, err, "the node accepts the prerequisite because its cache has the first commit")
	assert.Equal(t, second, uploaded.Sha)
	created, err := node.create("proj", "iwf/second-1", "worktrees/demo/second-1")
	require.NoError(t, err)
	assert.Equal(t, second, created.Head)

	_, err = node.upload("fresh", "refs/heads/main", incremental)
	requireRefusal(t, err, http.StatusConflict, relayproto.CodeMissingPrerequisites)
}

func TestGitRoutesConfineEveryPathToTheRoots(t *testing.T) {
	node := startGitNode(t)
	outside := realDir(t)
	if err := os.Symlink(outside, filepath.Join(node.root, "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	tests := []struct {
		name   string
		path   string
		status int
		code   relayproto.ErrorCode
	}{
		{name: "parent segment", path: "../escape", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "parent in the middle", path: "worktrees/../../escape", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "unix absolute", path: "/etc/passwd", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "backslash separator", path: `worktrees\x`, status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "drive letter", path: "C:/x", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "empty path", path: "", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "root itself", path: ".", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "inside the node cache", path: "relay-cache/proj.git/x", status: http.StatusBadRequest, code: relayproto.CodeInvalidPath},
		{name: "symlink out of the root", path: "escape/new", status: http.StatusForbidden, code: relayproto.CodeOutsideRoots},
	}
	operations := []struct {
		name string
		run  func(path string) error
	}{
		{name: "create", run: func(path string) error {
			_, err := node.create("proj", "iwf/x-1", path)
			return err
		}},
		{name: "exists", run: func(path string) error {
			_, err := node.exists("proj", path)
			return err
		}},
		{name: "remove", run: func(path string) error {
			return node.remove("proj", path, "iwf/x-1")
		}},
	}
	for _, op := range operations {
		for _, tt := range tests {
			t.Run(op.name+" "+tt.name, func(t *testing.T) {
				requireRefusal(t, op.run(tt.path), tt.status, tt.code)
				assertFolderEmpty(t, outside)
			})
		}
	}
}

func TestGitRoutesRefuseEveryBranchThatIsNotATaskBranch(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", "iwf/keep-1", "worktrees/demo/keep")
	require.NoError(t, err)

	tests := []struct {
		name   string
		branch string
		code   relayproto.ErrorCode
	}{
		{name: "base branch", branch: "main", code: relayproto.CodeNotTaskBranch},
		{name: "empty branch", branch: "", code: relayproto.CodeNotTaskBranch},
		{name: "user branch", branch: "feature/login", code: relayproto.CodeNotTaskBranch},
		{name: "look-alike prefix", branch: "iwfx/y", code: relayproto.CodeNotTaskBranch},
		{name: "full ref name", branch: "refs/heads/iwf/x", code: relayproto.CodeNotTaskBranch},
		{name: "traversal with a task prefix", branch: "../iwf/x", code: relayproto.CodeNotTaskBranch},
		{name: "task prefix with an invalid ref", branch: "iwf/../../main", code: relayproto.CodeInvalidRequest},
	}
	for _, tt := range tests {
		t.Run("create "+tt.name, func(t *testing.T) {
			_, err := node.create("proj", tt.branch, "worktrees/demo/refused")
			requireRefusal(t, err, http.StatusBadRequest, tt.code)
			exists, err := node.exists("proj", "worktrees/demo/refused")
			require.NoError(t, err)
			assert.False(t, exists, "a refused create leaves no worktree")
		})
		t.Run("remove "+tt.name, func(t *testing.T) {
			requireRefusal(t, node.remove("proj", "worktrees/demo/keep", tt.branch), http.StatusBadRequest, tt.code)
			exists, err := node.exists("proj", "worktrees/demo/keep")
			require.NoError(t, err)
			assert.True(t, exists, "a refused removal keeps the worktree")
			assert.True(t, gitOK(node.cache("proj"), "show-ref", "--verify", "--quiet", "refs/heads/iwf/keep-1"), "and the task branch")
		})
	}
}

func TestGitRoutesRefuseAnotherProtocolVersion(t *testing.T) {
	node := startGitNode(t)
	routes := []string{relayproto.GitBundlePath, relayproto.GitWorktreeCreatePath, relayproto.GitWorktreeExistsPath, relayproto.GitWorktreeRemovePath}
	tests := []struct {
		name    string
		version string
	}{
		{name: "other version", version: "99"},
		{name: "missing version", version: ""},
	}
	for _, route := range routes {
		for _, tt := range tests {
			t.Run(route+" "+tt.name, func(t *testing.T) {
				status, _ := node.rawPost(t, route, tt.version, []byte("{}"))

				assert.Equal(t, http.StatusUpgradeRequired, status)
			})
		}
	}
}

func TestGitBundleUploadRefusesMalformedInput(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	valid := bundleOf(t, master, "refs/heads/main")
	badJSON := append([]byte{0, 0, 0, 3}, []byte("{x}")...)

	tests := []struct {
		name   string
		body   []byte
		status int
		code   relayproto.ErrorCode
	}{
		{name: "zero length header", body: []byte{0, 0, 0, 0}, status: http.StatusBadRequest, code: relayproto.CodeInvalidRequest},
		{name: "oversized header", body: []byte{0xff, 0xff, 0xff, 0xff}, status: http.StatusBadRequest, code: relayproto.CodeInvalidRequest},
		{name: "header that is not JSON", body: badJSON, status: http.StatusBadRequest, code: relayproto.CodeInvalidRequest},
		{name: "traversal in the repo key", body: frameOf(t, relayproto.BundleHeader{Repo: "../x", Ref: "refs/heads/main"}), status: http.StatusBadRequest, code: relayproto.CodeInvalidRequest},
		{name: "ref that is not a full ref", body: frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "HEAD"}), status: http.StatusBadRequest, code: relayproto.CodeInvalidRequest},
		{name: "bundle that does not verify", body: append(frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"}), []byte("not a bundle")...), status: http.StatusUnprocessableEntity, code: relayproto.CodeBundleInvalid},
		{name: "ref the bundle does not carry", body: append(frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/nope"}), valid...), status: http.StatusUnprocessableEntity, code: relayproto.CodeBundleInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, answer := node.rawPost(t, relayproto.GitBundlePath, currentVersion(), tt.body)

			assert.Equal(t, tt.status, status)
			assert.Equal(t, tt.code, answer.Code, answer.Message)
		})
	}
}

func TestGitWorktreeRefusalsLeaveTheStateUnchanged(t *testing.T) {
	t.Run("a second worktree on the same path", func(t *testing.T) {
		node := startGitNode(t)
		master := newMasterRepo(t)
		commitFile(t, master, "a.txt", "1")
		_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
		require.NoError(t, err)
		_, err = node.create("proj", "iwf/one-1", "worktrees/demo/one")
		require.NoError(t, err)

		_, err = node.create("proj", "iwf/two-1", "worktrees/demo/one")

		requireRefusal(t, err, http.StatusConflict, relayproto.CodeWorktreeExists)
		assert.False(t, gitOK(node.cache("proj"), "show-ref", "--verify", "--quiet", "refs/heads/iwf/two-1"))
	})
	t.Run("a branch that already exists", func(t *testing.T) {
		node := startGitNode(t)
		master := newMasterRepo(t)
		commitFile(t, master, "a.txt", "1")
		_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
		require.NoError(t, err)
		_, err = node.create("proj", "iwf/dup-1", "worktrees/demo/first")
		require.NoError(t, err)

		_, err = node.create("proj", "iwf/dup-1", "worktrees/demo/second")

		requireRefusal(t, err, http.StatusConflict, relayproto.CodeBranchExists)
	})
	t.Run("a base that was never transferred", func(t *testing.T) {
		node := startGitNode(t)

		_, err := node.create("never", "iwf/x-1", "worktrees/demo/x")

		requireRefusal(t, err, http.StatusConflict, relayproto.CodeBaseNotTransferred)
	})
	t.Run("a removal of a folder that is not a worktree", func(t *testing.T) {
		node := startGitNode(t)
		master := newMasterRepo(t)
		commitFile(t, master, "a.txt", "1")
		_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
		require.NoError(t, err)
		plain := node.worktree("worktrees/demo/plain")
		require.NoError(t, os.MkdirAll(plain, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(plain, "work.txt"), []byte("mine"), 0o600))

		err = node.remove("proj", "worktrees/demo/plain", "iwf/plain-1")

		requireRefusal(t, err, http.StatusConflict, relayproto.CodeWorktreeRemoveRefused)
		assert.FileExists(t, filepath.Join(plain, "work.txt"), "the folder is not deleted")
	})
	t.Run("a removal of a worktree with uncommitted work", func(t *testing.T) {
		node := startGitNode(t)
		master := newMasterRepo(t)
		commitFile(t, master, "a.txt", "1")
		_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
		require.NoError(t, err)
		_, err = node.create("proj", "iwf/dirty-1", "worktrees/demo/dirty")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(node.worktree("worktrees/demo/dirty"), "notes.txt"), []byte("wip"), 0o600))

		err = node.remove("proj", "worktrees/demo/dirty", "iwf/dirty-1")

		requireRefusal(t, err, http.StatusConflict, relayproto.CodeWorktreeRemoveRefused)
		assert.FileExists(t, filepath.Join(node.worktree("worktrees/demo/dirty"), "notes.txt"), "the work is kept: the node never forces a removal")
	})
}

// (h) Each route logs its failures under its own name. The git routes keep the "relay git" wording their log filters match,
// and a git timeout keeps the git text the master sees.
func TestGitRoutesKeepTheGitLogWording(t *testing.T) {
	var logs lockedBuffer
	roots := testRoots(t)
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := NewGitHandler(roots, DefaultLimits(), logger)

	rec := directPost(t, handler.worktreeDiff, relayproto.GitWorktreeDiffPath, []byte("{"))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, logs.String(), "relay git request refused")

	limits := DefaultLimits()
	limits.GitTimeout = time.Nanosecond
	slow := NewGitHandler(roots, limits, logger)
	folder := filepath.Join(roots.Dirs()[0], "wt")
	require.NoError(t, os.MkdirAll(folder, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".git"), []byte("gitdir: nowhere\n"), 0o600))
	body, err := json.Marshal(relayproto.WorktreeDiffRequest{Path: "wt", Mode: relayproto.DiffLive})
	require.NoError(t, err)
	rec = directPost(t, slow.worktreeDiff, relayproto.GitWorktreeDiffPath, body)
	assert.Equal(t, http.StatusGatewayTimeout, rec.Code)
	assert.Contains(t, rec.Body.String(), "a git command ran past its time limit")
	assert.Contains(t, logs.String(), "relay git command timed out")

	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})
	rec = directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, bundleOf(t, master, "refs/heads/main")...))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	handler.failpoint = func(string) error { return errors.New("simulated failure") }
	createBody, err := json.Marshal(relayproto.CreateWorktreeRequest{Repo: "proj", BaseRef: "refs/heads/main", Branch: "iwf/boom-1", Path: "worktrees/demo/boom"})
	require.NoError(t, err)
	rec = directPost(t, handler.createWorktree, relayproto.GitWorktreeCreatePath, createBody)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Contains(t, logs.String(), "relay git request failed")
	assert.NotContains(t, logs.String(), "relay request", "no route logs under the unnamed message")
}
