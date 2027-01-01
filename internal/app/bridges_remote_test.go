package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	projecttreeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	terminaloutbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// A task that runs on an irelay node has a terminal target that names the node, although it has no worktree on this PC:
// the terminal module routes the open to the node.
func TestTaskTargetNamesTheNodeOfARemoteTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := createTask(t, application, workspace)
	stored, err := application.tasks.Lifecycle.Repository().SetNodeIfBacklog(ctx, task.ID, "node-ana")
	require.NoError(t, err)
	require.True(t, stored)
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	target, err := taskTargets(application.tasks.Get)(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, "node-ana", target.NodeID)
	assert.Equal(t, workspaceUUID(t, workspace), target.WorkspaceID)
	assert.Empty(t, target.Path, "the worktree of a remote task is not on this PC")
}

// The root of a task that runs on a node names the node and has no path on this PC: the file tree of the task is read
// from the node, never from a local folder (an empty path would be the working directory of the master).
func TestTaskRootOfARemoteTaskNamesItsNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := createTask(t, application, workspace)
	stored, err := application.tasks.Lifecycle.Repository().SetNodeIfBacklog(ctx, task.ID, "node-ana")
	require.NoError(t, err)
	require.True(t, stored)
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, root)
	assert.Equal(t, "node-ana", root.NodeID)
	assert.Empty(t, root.Path, "a remote task has no local path")
}

// A local task keeps its worktree as the root, with no node: the tree of a local task is unchanged.
func TestTaskRootOfALocalTaskIsItsWorktreeWithNoNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := startTask(t, application, createTask(t, application, workspace))
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, root)
	assert.Empty(t, root.NodeID)
	assert.Equal(t, task.WorktreePath, root.Path)
}

// fakeTaskTree is the node listing of a task: it records "task|project|dir" for each call.
type fakeTaskTree struct {
	entries []tasksmodels.NodeTreeEntry
	err     error
	calls   []string
}

func (f *fakeTaskTree) Execute(_ context.Context, id tasksmodels.TaskID, project string, dir string) ([]tasksmodels.NodeTreeEntry, error) {
	f.calls = append(f.calls, id.String()+"|"+project+"|"+dir)
	return f.entries, f.err
}

// The tree bridge reads the folder of the task on its node and maps the entries to the tree of the project_tree module.
func TestTaskTreeBridgeListsTheNodeFolderOfTheTask(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	list := &fakeTaskTree{entries: []tasksmodels.NodeTreeEntry{
		{Name: "src", Path: "src/lib", Directory: true},
		{Name: "a.txt", Path: "src/a.txt"},
	}}

	contents, err := (&taskTreeBridge{list: list}).List(context.Background(), projecttreemodels.TaskScope(id), "src")

	require.NoError(t, err)
	assert.Equal(t, "src", contents.Path)
	assert.Equal(t, []projecttreemodels.TreeEntry{
		{Name: "src", Path: "src/lib", Kind: projecttreemodels.TreeEntryDirectory},
		{Name: "a.txt", Path: "src/a.txt", Kind: projecttreemodels.TreeEntryFile},
	}, contents.Entries)
	assert.Equal(t, []string{tasksmodels.TaskIDFromUUID(id).String() + "||src"}, list.calls)
}

// A node that cannot be reached fails the listing with its typed refusal, so the tree shows the cause.
func TestTaskTreeBridgePropagatesANodeFailure(t *testing.T) {
	t.Parallel()
	list := &fakeTaskTree{err: werrors.ErrNodeNotReady}

	_, err := (&taskTreeBridge{list: list}).List(context.Background(), projecttreemodels.TaskScope(uuid.New()), "")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
}

// plainText is an answer that is not JSON: the body of the router's 404 on a node that predates a route.
type plainText string

// fakeNode is an irelay node that answers the worktree routes over the pinned mutual TLS channel. It records the route and
// the body of every request, so a test checks what reached the node.
type fakeNode struct {
	address     string
	fingerprint string
	mu          sync.Mutex
	seen        []string
	queries     []string
	bodies      []map[string]any
}

// startFakeNode serves answer on a TLS node that accepts only the master identity.
func startFakeNode(t *testing.T, master relayproto.Identity, answer func(route string, body map[string]any) (int, any)) *fakeNode {
	t.Helper()
	identity, err := relayproto.NewIdentity("node-1", time.Now())
	require.NoError(t, err)
	fake := &fakeNode{fingerprint: identity.Fingerprint}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		fake.mu.Lock()
		fake.seen = append(fake.seen, r.URL.Path)
		fake.queries = append(fake.queries, r.URL.RawQuery)
		fake.bodies = append(fake.bodies, body)
		fake.mu.Unlock()
		status, out := answer(r.URL.Path, body)
		if text, ok := out.(plainText); ok {
			// A node without the route answers the router's plain 404, which is not a protocol refusal.
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, string(text))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(out)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = relayproto.ServerTLS(identity, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	fake.address = strings.TrimPrefix(srv.URL, "https://")
	return fake
}

// fakeTaskLoad answers the task the test built.
type fakeTaskLoad struct {
	task tasksmodels.Task
}

func (f fakeTaskLoad) Execute(context.Context, tasksmodels.TaskID) (tasksmodels.Task, error) {
	return f.task, nil
}

// fakeEndpoints answers the node the test built.
type fakeEndpoints struct {
	endpoint terminaloutbound.NodeEndpoint
	found    bool
}

func (f fakeEndpoints) Lookup(context.Context, string) (terminaloutbound.NodeEndpoint, bool, error) {
	return f.endpoint, f.found, nil
}

// nodeBridgeFor builds the bridge of a task that runs on node-1 with the worktree under worktrees/demo/task-1, and the
// node that answers answer. The task scope it returns is the task of that worktree.
func nodeBridgeFor(t *testing.T, answer func(route string, body map[string]any) (int, any)) (*nodeWorktreeBridge, *fakeNode, projecttreemodels.ProjectScope) {
	t.Helper()
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	node := startFakeNode(t, master, answer)
	worktrees := t.TempDir()
	id := uuid.New()
	task := tasksmodels.Task{NodeID: "node-1", WorktreePath: filepath.Join(worktrees, "demo", "task-1")}
	endpoints := fakeEndpoints{found: true, endpoint: terminaloutbound.NodeEndpoint{ID: "node-1", Address: node.address, Fingerprint: node.fingerprint, Enabled: true}}
	bridge := newNodeWorktreeBridge(fakeTaskLoad{task: task}, endpoints, master, worktrees)
	return bridge, node, projecttreemodels.TaskScope(id)
}

// The file of a task is read on its node: the request names the worktree as a workspace-relative path with forward
// slashes, and the content and the name come back as the node answered them.
func TestNodeWorktreeReadsTheFileOfTheTaskOnItsNode(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(route string, body map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"content": "package app"}
	})

	file, err := bridge.ReadFile(context.Background(), scope, "app/main.go")

	require.NoError(t, err)
	assert.Equal(t, projecttreemodels.ProjectFile{Name: "main.go", Path: "app/main.go", Content: "package app"}, file)
	assert.Equal(t, []string{relayproto.GitWorktreeReadPath}, node.seen)
	assert.Equal(t, map[string]any{"path": "demo/task-1", "file": "app/main.go"}, node.bodies[0])
}

// A local task, an unknown node and a disabled node are refused before any node is called: nothing is read from this PC.
func TestNodeWorktreeNeverReachesALocalTaskOrAnUnavailableNode(t *testing.T) {
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	node := startFakeNode(t, master, func(string, map[string]any) (int, any) { return http.StatusOK, map[string]any{} })
	worktrees := t.TempDir()
	enabled := fakeEndpoints{found: true, endpoint: terminaloutbound.NodeEndpoint{ID: "node-1", Address: node.address, Fingerprint: node.fingerprint, Enabled: true}}
	disabled := enabled
	disabled.endpoint.Enabled = false
	cases := map[string]*nodeWorktreeBridge{
		"a local task":    newNodeWorktreeBridge(fakeTaskLoad{task: tasksmodels.Task{WorktreePath: filepath.Join(worktrees, "demo", "t")}}, enabled, master, worktrees),
		"a disabled node": newNodeWorktreeBridge(fakeTaskLoad{task: tasksmodels.Task{NodeID: "node-1", WorktreePath: filepath.Join(worktrees, "demo", "t")}}, disabled, master, worktrees),
		"an unknown node": newNodeWorktreeBridge(fakeTaskLoad{task: tasksmodels.Task{NodeID: "gone", WorktreePath: filepath.Join(worktrees, "demo", "t")}}, fakeEndpoints{}, master, worktrees),
	}
	for name, bridge := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := bridge.ReadFile(context.Background(), projecttreemodels.TaskScope(uuid.New()), "a.txt")

			require.Error(t, err)
			assert.Empty(t, node.seen)
		})
	}
}

// The refusals of the node become the errors of the module, so the viewer shows the same message a local root would.
func TestNodeWorktreeMapsTheRefusalsOfTheNodeToTheModuleErrors(t *testing.T) {
	cases := map[relayproto.ErrorCode]error{
		relayproto.CodeNotFound:     projecttreeerrors.PathNotFound("a.txt"),
		relayproto.CodeOutsideRoots: projecttreeerrors.PathOutsideRoot("a.txt"),
		relayproto.CodeInvalidPath:  projecttreeerrors.InvalidPath("a.txt"),
		relayproto.CodeFileTooLarge: projecttreeerrors.FileTooLarge("a.txt"),
		relayproto.CodeNotText:      projecttreeerrors.NotText("a.txt"),
		relayproto.CodeNotAFile:     projecttreeerrors.NotAFile("a.txt"),
	}
	for code, want := range cases {
		t.Run(string(code), func(t *testing.T) {
			bridge, _, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
				return http.StatusBadRequest, map[string]any{"code": code, "message": "refused"}
			})

			_, err := bridge.ReadFile(context.Background(), scope, "a.txt")

			require.ErrorIs(t, err, want)
		})
	}
}

// The HEAD content is the committed text; a file git does not know has no baseline.
func TestNodeWorktreeBaseIsNilWhenGitDoesNotKnowTheFile(t *testing.T) {
	bridge, _, scope := nodeBridgeFor(t, func(route string, body map[string]any) (int, any) {
		if body["file"] == "new.txt" {
			return http.StatusOK, map[string]any{"found": false}
		}
		return http.StatusOK, map[string]any{"found": true, "content": "v1"}
	})

	head, err := bridge.BaseContent(context.Background(), scope, "a.txt")
	require.NoError(t, err)
	require.NotNil(t, head)
	assert.Equal(t, "v1", *head)

	unknown, err := bridge.BaseContent(context.Background(), scope, "new.txt")
	require.NoError(t, err)
	assert.Nil(t, unknown)
}

// The git panel gets the changes with their kinds and flags, as the local status reports them.
func TestNodeWorktreeChangesCarryTheKindsAndFlags(t *testing.T) {
	bridge, _, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"changes": []map[string]any{
			{"path": "a.txt", "kind": "modified", "staged": false, "unstaged": true},
			{"path": "b.txt", "kind": "untracked", "staged": false, "unstaged": true},
			{"path": "c.txt", "kind": "added", "staged": true, "unstaged": false},
		}}
	})

	changes, err := bridge.Changes(context.Background(), scope)

	require.NoError(t, err)
	assert.Equal(t, []projecttreemodels.GitChange{
		{Path: "a.txt", Kind: projecttreemodels.GitChangeModified, Unstaged: true},
		{Path: "b.txt", Kind: projecttreemodels.GitChangeUntracked, Unstaged: true},
		{Path: "c.txt", Kind: projecttreemodels.GitChangeAdded, Staged: true},
	}, changes)
}

// A change list the node cut is not shown as the whole list: the git panel gets an error instead of a partial list.
func TestNodeWorktreeRefusesAChangeListTheNodeCut(t *testing.T) {
	bridge, _, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{
			"changes":   []map[string]any{{"path": "a.txt", "kind": "untracked", "staged": false, "unstaged": true}},
			"truncated": true,
		}
	})

	changes, err := bridge.Changes(context.Background(), scope)

	require.ErrorIs(t, err, projecttreeerrors.RemoteChangesTruncated(), "a cut list must not be shown as the complete one")
	assert.Nil(t, changes)
}

// The master asks the node for a cut list with the opt-in, so the node answers it and the master refuses it with its typed
// refusal, instead of an older node refusing it as a generic too-large error.
func TestNodeWorktreeAsksForTheCutListAndRefusesItTyped(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"changes": []map[string]any{}, "truncated": true}
	})

	_, err := bridge.Changes(context.Background(), scope)

	require.ErrorIs(t, err, projecttreeerrors.RemoteChangesTruncated())
	assert.Equal(t, []string{relayproto.GitWorktreeChangesPath}, node.seen)
	assert.Equal(t, []string{relayproto.AllowTruncatedQuery}, node.queries)
	assert.Equal(t, map[string]any{"path": "demo/task-1"}, node.bodies[0])
}

// The `@` suggestions and the content search come from the node listing and the node search.
func TestNodeWorktreeFilesAndSearchComeFromTheNode(t *testing.T) {
	bridge, _, scope := nodeBridgeFor(t, func(route string, body map[string]any) (int, any) {
		if route == relayproto.GitWorktreeFilesPath {
			return http.StatusOK, map[string]any{"files": []string{"a.txt", "b/c.txt"}}
		}
		return http.StatusOK, map[string]any{"files": []map[string]any{{
			"path": "a.txt", "total": 1, "matches": []map[string]any{{"line": 1, "col": 2, "len": 3, "snippet": "xabc"}},
		}}, "truncated": true}
	})
	query, err := projecttreemodels.NewContentQuery("abc", false, false, false)
	require.NoError(t, err)

	files, err := bridge.Files(context.Background(), scope)
	require.NoError(t, err)
	assert.Equal(t, []string{"a.txt", "b/c.txt"}, files)

	result, err := bridge.Search(context.Background(), scope, query)
	require.NoError(t, err)
	assert.Equal(t, projecttreemodels.ContentResult{
		Files:     []projecttreemodels.ContentFile{{Path: "a.txt", Total: 1, Matches: []projecttreemodels.ContentMatch{{Line: 1, Col: 2, Len: 3, Snippet: "xabc"}}}},
		Truncated: true,
	}, result)
}

// The image check asks for no bytes, and the read asks for them.
func TestNodeWorktreeImageCheckAndReadAskForTheRightThing(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"content": "AQI="}
	})

	require.NoError(t, bridge.CheckImage(context.Background(), scope, "pic.png"))
	image, err := bridge.ReadImage(context.Background(), scope, "pic.png")

	require.NoError(t, err)
	assert.Equal(t, []byte{1, 2}, image.Content)
	assert.Equal(t, true, node.bodies[0]["check_only"])
	assert.Equal(t, false, node.bodies[1]["check_only"])
}
