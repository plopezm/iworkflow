package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task on an irelay node that runs its agent in chat is refused before the claim: no worktree is created and the task
// stays in backlog, so the user can switch the agent to its terminal mode and start it again. Nothing runs on this PC.
func TestStartTaskRefusesAStreamJSONRemoteTaskBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeChat
	fx := newStartFixture(task)
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "los nodos irelay solo ejecutan agentes en modo terminal")
	assert.Zero(t, fx.repo.claims, "a refused remote task is never claimed")
	assert.Empty(t, fx.worktrees.created)
	assert.Empty(t, fx.runtime.started, "no agent starts for it")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// Images are files of this PC that a node cannot read, so a remote task with images is refused before the claim.
func TestStartTaskRefusesImagesOfARemoteTaskBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	fx := newStartFixture(task)
	fx.attachments.listed = []models.StoredAttachment{stored("a.png")}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "adjuntar imágenes")
	assert.Zero(t, fx.repo.claims)
	assert.Empty(t, fx.worktrees.created)
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// A TUI remote task starts its agent on its node: the launch and the prompt carry the node, and no folder of this PC
// (the related projects) reaches the agent.
func TestStartTaskStartsARemoteTUIAgentOnItsNode(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	task.Agent = claudeAgent(t)
	fx := newStartFixture(task)
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})
	useCase.SetNodeTransfer(&nodeBundler{}, &nodeTransfer{})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, "node-ana", fx.runtime.started[0].node, "the launch runs on the node of the task")
	assert.Empty(t, fx.runtime.started[0].options.AddDirs, "the related folders of this PC are not sent to the node")
	require.NotEmpty(t, fx.runtime.sent)
	assert.Equal(t, "node-ana", fx.runtime.sent[0].node, "the first prompt goes to the node")
	assert.Equal(t, []string{"node-ana"}, fx.worktrees.createdNodes, "the worktree is created on the node")
}

// PRESERVE: a local TUI task launches with no node in its context, as before.
func TestStartTaskLocalTUILaunchCarriesNoNode(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.ViewMode = models.AgentViewModeTerminal
	fx := newStartFixture(task)

	_, err := fx.start(fixedUUID(uuid.New())).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.Empty(t, fx.runtime.started[0].node)
}

// A remote task with related projects is refused before the claim. Their folders are on this PC, which the node does not
// hold, so a start on the node would drop them without a word.
func TestStartTaskRefusesARemoteTaskWithRelatedProjectsBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	claude, err := models.ParseRuntimeID("claude")
	require.NoError(t, err)
	task.Agent = models.TaskAgentOptions{Runtime: &claude}
	fx := newStartFixture(task)
	fx.related.stored[task.ID.String()] = []string{"ws-api"}
	bundler, transfer := &nodeBundler{}, &nodeTransfer{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})
	useCase.SetNodeTransfer(bundler, transfer)

	_, err = useCase.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "proyectos relacionados solo se ejecutan en este PC")
	assert.Zero(t, fx.repo.claims, "a refused remote task is never claimed")
	assert.Empty(t, bundler.calls, "no base is packed for it")
	assert.Empty(t, transfer.sent, "nothing is sent to the node")
	assert.Empty(t, fx.worktrees.created, "no worktree is created, on the node or here")
	assert.Empty(t, fx.runtime.started, "no agent starts for it")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// The nodes run Claude Code only. An agent they cannot run is refused before the claim, so no worktree is created on the
// node for a task that then fails.
func TestStartTaskRefusesAnAgentTheNodesCannotRunBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	pi, err := models.ParseRuntimeID("pi")
	require.NoError(t, err)
	task.Agent = models.TaskAgentOptions{Runtime: &pi}
	fx := newStartFixture(task)
	bundler, transfer := &nodeBundler{}, &nodeTransfer{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodePrograms(readyPrograms{})
	useCase.SetNodeTransfer(bundler, transfer)

	_, err = useCase.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "solo ejecutan Claude Code, pi y gentle-shell")
	assert.Zero(t, fx.repo.claims, "a refused remote task is never claimed")
	assert.Empty(t, bundler.calls, "no base is packed for it")
	assert.Empty(t, transfer.sent, "nothing is sent to the node")
	assert.Empty(t, fx.worktrees.created, "no worktree is created for it")
	assert.Empty(t, fx.runtime.started, "no agent starts for it")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}
