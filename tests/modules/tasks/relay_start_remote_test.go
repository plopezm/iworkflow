package tasks_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/di"
)

// spawnRecorder is the node terminal of the tests: it records the agent programs the node is asked to run, and answers with
// a session id. The terminal stream of the node is not part of the start, so it is not simulated here.
type spawnRecorder struct {
	mu    sync.Mutex
	calls []models.TaskID
}

func (s *spawnRecorder) SpawnOnNode(_ context.Context, taskID models.TaskID, _ outbound.NodeProgram) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, taskID)
	return "session-" + taskID.String(), nil
}

func (s *spawnRecorder) spawned() []models.TaskID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]models.TaskID(nil), s.calls...)
}

var _ outbound.NodeAgentTerminal = (*spawnRecorder)(nil)

// unusedLocalTerminal is this PC's terminal. The router registers the terminal agents only when a terminal exists, so the
// composition needs one; a node task never spawns it, so a spawn here fails the test loudly.
type unusedLocalTerminal struct{}

func (unusedLocalTerminal) Spawn(context.Context, models.TaskID, []string, []outbound.InteractiveEnvVar, string, models.ResourceLimits) (string, error) {
	return "", errLocalTerminalUsed
}

func (unusedLocalTerminal) Close(context.Context, models.TaskID) error { return nil }

func (unusedLocalTerminal) SessionOf(models.TaskID) (string, bool) { return "", false }

func (unusedLocalTerminal) SetExitHandler(func(models.TaskID, *int32)) {}

var errLocalTerminalUsed = errors.New("a task on a node must not spawn a terminal on this PC")

var _ outbound.InteractiveTerminal = unusedLocalTerminal{}

// claudeTaskAgent chooses Claude Code, the only agent the nodes run.
func claudeTaskAgent(t *testing.T) models.TaskAgentOptions {
	t.Helper()
	claude, err := models.ParseRuntimeID("claude")
	require.NoError(t, err)
	return models.TaskAgentOptions{Runtime: &claude}
}

// A remote task is created with its node through the create use case, and started through the real start use case over
// SQLite. The start claims the task with its node, sends the base of the repository to the in-process irelay node, creates
// the worktree on the node, and launches the agent there. Nothing sets the node after the claim.
func TestRelayStartRunsARemoteTaskOnItsNodeThroughSQLite(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	repo := newRepo(t)
	workspace := newGitRepository(t)
	workspaceID := insertWorkspace(t, repo.DB, workspace)
	spawns := &spawnRecorder{}
	module := relayModule(t, repo, workspace, worktrees, endpoint, master, spawns)
	ctx := context.Background()

	created, err := module.Create.Execute(ctx, models.NewTask{
		WorkspaceID: workspaceID,
		Title:       "remota",
		Prompt:      "arregla el login",
		ViewMode:    models.AgentViewModeTerminal,
		Agent:       claudeTaskAgent(t),
		NodeID:      endpoint.ID,
	})
	require.NoError(t, err)
	require.Equal(t, endpoint.ID, created.Task.NodeID)

	started, err := module.Start.Execute(ctx, created.Task.ID)

	require.NoError(t, err, "a remote task must start on its node: the claim is made with the node it was created with")
	require.Nil(t, started.Error, "the start must not fail the task")
	stored := found(t, repo, created.Task.ID)
	assert.Equal(t, endpoint.ID, stored.NodeID, "the node of the task is unchanged by the claim")
	assert.Equal(t, models.StatusStarting, stored.Status, "the claim moved the task out of backlog and the agent launch did not fail it")
	require.NotEmpty(t, stored.Branch)

	// The base travelled: the node's worktree starts from the commit the master holds on main.
	relative, err := filepath.Rel(worktrees, stored.WorktreePath)
	require.NoError(t, err)
	nodeWorktree := filepath.Join(nodeRoot, relative)
	require.FileExists(t, filepath.Join(nodeWorktree, ".git"), "the worktree is created on the node, at the same relative path")
	assert.Equal(t, gitCmd(t, workspace, "rev-parse", "main"), gitCmd(t, nodeWorktree, "rev-parse", "HEAD"),
		"the node worktree starts from the base the master sent")
	cache := filepath.Join(nodeRoot, "relay-cache", outbound.NodeRepoKey(workspace)+".git")
	assert.Equal(t, stored.Branch, gitCmd(t, cache, "rev-parse", "--abbrev-ref", stored.Branch))

	assert.Equal(t, []models.TaskID{created.Task.ID}, spawns.spawned(), "the agent is launched on the node, once")
}

// relayModule is the tasks module of the relay tests: the node is the endpoint, its terminal is spawns, and the master
// identity is master.
func relayModule(t *testing.T, repo *Repo, workspace string, worktrees string, endpoint outbound.NodeEndpoint, master relayproto.Identity, spawns *spawnRecorder) *di.Module {
	t.Helper()
	module, err := di.NewModule(di.Deps{
		DB:             repo.DB,
		Workspaces:     listingLookup{workspaceLookup{repo: repo}},
		AttachmentsDir: t.TempDir(),
		WorktreesDir:   worktrees,
		Binaries:       testBinaries,
		LaunchSettings: claudeSettings{},
		DiffExplainer:  stubExplainer{},
		NodeCatalog:    nodeCatalogOf{{ID: endpoint.ID, Name: endpoint.Name}},
		NodeEndpoints:  nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}},
		RelayIdentity:  master,
		NodeTerminal:   spawns,
		Terminal:       unusedLocalTerminal{},
	})
	require.NoError(t, err)
	return module
}

// A node that does not have Claude Code refuses the start before the claim: the task stays in backlog with no branch, the
// agent is not launched, and the node receives nothing, not even the base of the repository.
func TestRelayStartRefusesAClaudeTheNodeDoesNotHave(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	absent := filepath.Join(t.TempDir(), "claude-not-installed")
	endpoint, nodeRoot, _ := startRelayNodeWithBins(t, master, true, map[string]string{"claude": absent})
	repo := newRepo(t)
	workspace := newGitRepository(t)
	workspaceID := insertWorkspace(t, repo.DB, workspace)
	spawns := &spawnRecorder{}
	module := relayModule(t, repo, workspace, worktrees, endpoint, master, spawns)
	ctx := context.Background()
	created, err := module.Create.Execute(ctx, models.NewTask{
		WorkspaceID: workspaceID,
		Title:       "remota",
		Prompt:      "arregla el login",
		ViewMode:    models.AgentViewModeTerminal,
		Agent:       claudeTaskAgent(t),
		NodeID:      endpoint.ID,
	})
	require.NoError(t, err)

	_, err = module.Start.Execute(ctx, created.Task.ID)

	require.ErrorIs(t, err, werrors.NodeProgramMissing("claude"), "the refusal names the missing agent")
	stored := found(t, repo, created.Task.ID)
	assert.Equal(t, models.StatusBacklog, stored.Status, "the task stays in backlog")
	assert.Empty(t, spawns.spawned(), "the agent is not launched")
	entries, err := os.ReadDir(nodeRoot)
	require.NoError(t, err)
	assert.Empty(t, entries, "the node receives nothing: no base, no worktree")
}
