package tasks_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// The live diff of a remote task is read from its worktree on the node: the commits the agent made there, its edits and
// its new files, against the base the task started from. The master never sees the node's commits, so it asks the node.
func TestRelayRemoteLiveDiffComesFromTheNodeWorktree(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)

	ref := bundleTransfer(t, remote, repo, repoKey, "main")
	worktree, err := remote.ForNode(endpoint.ID)
	require.NoError(t, err)
	path := filepath.Join(worktrees, "ws", "task-diff")
	require.NoError(t, worktree.Create(outbound.WithNodeBase(context.Background(), ref), repo, "main", "iwf/task-diff", path))

	folder := filepath.Join(nodeRoot, "ws", "task-diff")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "committed.txt"), []byte("first\n"), 0o600))
	gitAs(t, folder, "add", "committed.txt")
	gitAs(t, folder, "commit", "-m", "agent commit")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "untracked.txt"), []byte("loose\n"), 0o600))

	live, err := worktree.DiffLive(context.Background(), path, "main")
	require.NoError(t, err)
	assert.Contains(t, live.Patch, "+first", "the committed change of the node is in the live diff")
	assert.Contains(t, live.Patch, "+loose", "an untracked file of the node is in the live diff")
	assert.Contains(t, live.Stat, "committed.txt")
	require.Len(t, live.Commits, 1)
	assert.Contains(t, live.Commits[0], "agent commit")
	assert.False(t, live.Truncated)

	committed, err := worktree.DiffCommitted(context.Background(), path, "main")
	require.NoError(t, err)
	assert.Contains(t, committed.Patch, "+first")
	assert.False(t, strings.Contains(committed.Patch, "+loose"), "the committed diff leaves untracked files out")
	assert.Equal(t, live.Commits, committed.Commits)
}

// gitAs runs git in dir with a fixed identity, so a commit made on the node does not depend on the machine's config.
func gitAs(t *testing.T, dir string, args ...string) string {
	t.Helper()
	all := append([]string{"-c", "user.name=relay-test", "-c", "user.email=relay-test@example.invalid"}, args...)
	return gitCmd(t, dir, all...)
}
