package application_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// startRemotes records the nodes a start resolves. Scope A has no remote host yet, so every node is refused.
type startRemotes struct {
	resolved []string
}

func (r *startRemotes) ForNode(nodeID string) (outbound.Worktree, error) {
	r.resolved = append(r.resolved, nodeID)
	return nil, werrors.ErrNodeNotReady
}

// A remote task is refused by its node host before the claim: no local worktree is created, nothing is claimed and
// the task stays in backlog.
func TestStartTaskRefusesARemoteTaskThroughItsHostBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	fx := newStartFixture(task)
	remotes := &startRemotes{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(remotes)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Equal(t, []string{"node-ana"}, remotes.resolved)
	assert.Zero(t, fx.repo.claims, "a remote task is never claimed on this PC")
	assert.Empty(t, fx.worktrees.created, "the local worktree is never created for a remote task")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// A local task never asks a remote host and starts with its worktree on this PC.
func TestStartTaskNeverAsksARemoteHostForALocalTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	remotes := &startRemotes{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(remotes)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Empty(t, remotes.resolved)
	assert.NotEmpty(t, fx.worktrees.created)
}

// nodeBundler hands out one bundle per call and can fail; nodeTransfer records what it sends and can fail.
type nodeBundler struct {
	err   error
	calls []string
}

func (b *nodeBundler) BundleBase(_ context.Context, repo string, base string, tips []string, dir string) (outbound.NodeBundle, error) {
	b.calls = append(b.calls, repo+"|"+base)
	if b.err != nil {
		return outbound.NodeBundle{}, b.err
	}
	if len(tips) != 0 {
		return outbound.NodeBundle{}, errors.New("the master must not assume what a node holds")
	}
	return outbound.NodeBundle{Path: filepath.Join(dir, "base.bundle"), Tip: "tip-" + repo, Kind: outbound.BaseLocal}, nil
}

type nodeTransfer struct {
	err  error
	sent []string
}

func (n *nodeTransfer) TransferBase(_ context.Context, nodeID string, repoKey string, _ string, tip string) (string, error) {
	n.sent = append(n.sent, nodeID+"|"+repoKey+"|"+tip)
	if n.err != nil {
		return "", n.err
	}
	return "refs/iwf-relay-bundle/" + tip, nil
}

// claudeAgent is the agent of a remote task in the tests: Claude Code, the only one the nodes run.
func claudeAgent(t *testing.T) models.TaskAgentOptions {
	t.Helper()
	claude, err := models.ParseRuntimeID("claude")
	require.NoError(t, err)
	return models.TaskAgentOptions{Runtime: &claude}
}

// readyRemotes accepts every node, so the start goes past its host check.
type readyRemotes struct{}

func (readyRemotes) ForNode(string) (outbound.Worktree, error) { return &fakeWorktree{}, nil }

// A remote task sends the committed base to its node and creates the worktree from the ref the node stored; the base
// branch is checked without the node in the context.
func TestStartTaskSendsTheBaseBeforeCreatingTheRemoteWorktree(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	// A node runs its agents in their terminal UI only, so a remote task starts in terminal mode, with Claude Code: the only
	// agent a node runs. A task with no agent is refused before the claim, so the fixture names one.
	task.ViewMode = models.AgentViewModeTerminal
	task.Agent = claudeAgent(t)
	fx := newStartFixture(task)
	bundler, transfer := &nodeBundler{}, &nodeTransfer{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})
	useCase.SetNodeTransfer(bundler, transfer)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, transfer.sent, 1)
	assert.Contains(t, transfer.sent[0], "node-ana|"+outbound.NodeRepoKey(fx.worktrees.created[0].repo))
	require.Len(t, fx.worktrees.created, 1)
	assert.Equal(t, "refs/iwf-relay-bundle/tip-"+fx.worktrees.created[0].repo, fx.worktrees.createdBases[0])
	assert.Equal(t, "node-ana", fx.worktrees.createdNodes[0])
	assert.Equal(t, []string{""}, fx.worktrees.branchNodes, "the base branch is checked on the master repository")
}

// A base that cannot be packed or sent fails the start with the task back in backlog and no worktree created.
func TestStartTaskKeepsTheTaskInBacklogWhenTheBaseCannotBeSent(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		bundler  *nodeBundler
		transfer *nodeTransfer
	}{
		"bundle fails":   {bundler: &nodeBundler{err: outbound.ErrNodeBaseMissing}, transfer: &nodeTransfer{}},
		"transfer fails": {bundler: &nodeBundler{}, transfer: &nodeTransfer{err: werrors.ErrNodeNotReady}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			task := newTask(models.StatusBacklog)
			task.NodeID = "node-ana"
			fx := newStartFixture(task)
			useCase := fx.start(fixedUUID(uuid.New()))
			useCase.SetRemoteWorktrees(readyRemotes{})
			useCase.SetNodePrograms(readyPrograms{})
			useCase.SetNodeTransfer(tc.bundler, tc.transfer)

			_, err := useCase.Execute(context.Background(), task.ID)

			require.Error(t, err)
			assert.Empty(t, fx.worktrees.created)
			assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
		})
	}
}

// Without the transfer wiring a remote task is refused as not ready, never started locally.
func TestStartTaskRefusesARemoteTaskWithoutATransfer(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	task.Agent = claudeAgent(t)
	fx := newStartFixture(task)
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, fx.worktrees.created)
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// A local task never packs or sends anything, even with the transfer wired.
func TestStartTaskNeverSendsABaseForALocalTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	bundler, transfer := &nodeBundler{}, &nodeTransfer{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetNodeTransfer(bundler, transfer)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Empty(t, bundler.calls)
	assert.Empty(t, transfer.sent)
	assert.Empty(t, fx.worktrees.createdBases[0])
}
