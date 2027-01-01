package app

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/restart"
	"iworkflow/internal/irelay"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	relaymodels "iworkflow/internal/modules/relay_nodes/domain/models"
	relaypersistence "iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/persistence"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

// wiringNodeID is the identifier the node of these tests is registered under.
const wiringNodeID = "node-ana"

// startWiringNode runs an irelay node over root the way cmd/irelay does: its own identity, its roots and the limits,
// served on a loopback listener that accepts only the master identity. It returns the address the master dials and the
// node fingerprint. The node stops when the test ends.
func startWiringNode(t *testing.T, master relayproto.Identity, root string, opts ...irelay.Option) (string, string) {
	t.Helper()
	node, err := relayproto.NewIdentity("ana", time.Now())
	require.NoError(t, err)
	roots, err := irelay.NewRoots([]string{root})
	require.NoError(t, err)
	ln, err := irelay.Listen(context.Background(), "127.0.0.1:0")
	require.NoError(t, err)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- irelay.ServeListener(ctx, ln, node, master.Fingerprint, roots, irelay.DefaultLimits(), irelay.NewEventHub(logger), logger, opts...)
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
	return ln.Addr().String(), node.Fingerprint
}

// registerWiringNode stores the node in the relay registry of db, the table the composed relay_nodes module reads.
func registerWiringNode(t *testing.T, db *sql.DB, address string, fingerprint string) {
	t.Helper()
	node, err := relaymodels.NewNode(wiringNodeID, "Ana", address, fingerprint, true, time.Now())
	require.NoError(t, err)
	require.NoError(t, relaypersistence.NewNodeRepository(db).Save(context.Background(), node))
}

// composeMaster composes the server over db with master as its relay identity and a worktrees folder the test knows.
// It returns the application and that folder, with symbolic links resolved as the worktrees of the server are.
func composeMaster(t *testing.T, db *sql.DB, master relayproto.Identity) (*App, string) {
	t.Helper()
	cfg := NewTestConfig(t)
	cfg.WorktreesDir = resolvedDir(t, t.TempDir())
	application, err := New(context.Background(), Deps{
		DB:            db,
		Config:        cfg,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		StaticDir:     t.TempDir(),
		Listen:        listen.Info{Addr: netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), 3000)},
		Restart:       restart.NewHandle(),
		RelayIdentity: master,
	})
	require.NoError(t, err)
	return application, cfg.WorktreesDir
}

// resolvedDir returns dir with its symbolic links resolved.
func resolvedDir(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return resolved
}

// claimWorktree creates a task through the composed module and claims its worktree at path, as a started task has it.
// The claim here is made with no node, as the task was created, and the node is set afterwards with the same statement the
// persistence tests use to make a task remote: the test only needs a claimed row that lives on a node. An empty node
// leaves the task local.
func claimWorktree(t *testing.T, db *sql.DB, application *App, workspace workspacesmodels.Workspace, node string, path string) tasksmodels.Task {
	t.Helper()
	ctx := context.Background()
	task := createTask(t, application, workspace)
	claimed, err := application.tasks.Lifecycle.Repository().ClaimForStart(ctx, task.ID, "", "iwf/arregla-login", path, "main")
	require.NoError(t, err)
	require.True(t, claimed)
	if node != "" {
		_, err := db.ExecContext(ctx, "UPDATE tasks SET node_id = ? WHERE id = ?", node, task.ID.String())
		require.NoError(t, err)
	}
	started, err := application.tasks.Get.Execute(ctx, task.ID)
	require.NoError(t, err)
	return started
}

// The remote task reads its files through the composed server: a file, the changes and the search of the worktree on the
// node are the node's, and the node is the one the relay registry names.
func TestRemoteTaskFilesChangesAndSearchComeFromItsNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	nodeRoot := resolvedDir(t, t.TempDir())
	address, fingerprint := startWiringNode(t, master, nodeRoot)
	registerWiringNode(t, db, address, fingerprint)
	application, worktrees := composeMaster(t, db, master)
	workspace := registerRepository(t, application)
	task := claimWorktree(t, db, application, workspace, wiringNodeID, filepath.Join(worktrees, "demo", "arregla-login"))

	folder := filepath.Join(nodeRoot, "demo", "arregla-login")
	require.NoError(t, os.MkdirAll(folder, 0o750))
	runGit(t, folder, "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "README.md"), []byte("hola remoto\n"), 0o600))
	runGit(t, folder, "add", "README.md")
	runGit(t, folder, "-c", "user.name=iworkflow", "-c", "user.email=iworkflow@example.com", "commit", "-q", "-m", "init")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "README.md"), []byte("hola remoto editado\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "nuevo.txt"), []byte("texto nuevo\n"), 0o600))
	scope := projecttreemodels.TaskScope(task.ID.UUID())

	file, err := application.projectTree.ReadFile.Execute(ctx, scope, "README.md")
	require.NoError(t, err)
	assert.Equal(t, "hola remoto editado\n", file.Content)

	changes, err := application.projectTree.GitChanges.Execute(ctx, scope)
	require.NoError(t, err)
	kinds := make(map[string]projecttreemodels.GitChangeKind, len(changes))
	for _, change := range changes {
		kinds[change.Path] = change.Kind
	}
	assert.Equal(t, map[string]projecttreemodels.GitChangeKind{
		"README.md": projecttreemodels.GitChangeModified,
		"nuevo.txt": projecttreemodels.GitChangeUntracked,
	}, kinds)

	query, err := projecttreemodels.NewContentQuery("remoto", false, false, false)
	require.NoError(t, err)
	found, err := application.projectTree.SearchContent.Execute(ctx, scope, query)
	require.NoError(t, err)
	paths := make([]string, 0, len(found.Files))
	for _, match := range found.Files {
		paths = append(paths, match.Path)
	}
	assert.Equal(t, []string{"README.md"}, paths)

	names, err := application.projectTree.SearchFiles.Execute(ctx, scope, "nuevo")
	require.NoError(t, err)
	assert.Equal(t, []string{"nuevo.txt"}, names)
}

// PRESERVE: a local task reads its files from this PC exactly as before, with no node registered.
func TestLocalTaskFilesAreReadFromThisPCUnchanged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	db := dbtest.New(t)
	application, worktrees := composeMaster(t, db, master)
	workspace := registerRepository(t, application)
	folder := filepath.Join(worktrees, "demo", "local")
	require.NoError(t, os.MkdirAll(folder, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "README.md"), []byte("hola local\n"), 0o600))
	task := claimWorktree(t, db, application, workspace, "", folder)

	file, err := application.projectTree.ReadFile.Execute(ctx, projecttreemodels.TaskScope(task.ID.UUID()), "README.md")

	require.NoError(t, err)
	assert.Equal(t, "hola local\n", file.Content)
}
