package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// The task form warns when the local repository of the workspace is dirty: the check reads the repository of the
// workspace, through the worktree port, and reports what git reports.
func TestWorkspaceDirtyReportsTheDirtyTreeOfTheWorkspaceRepository(t *testing.T) {
	worktrees := &fakeWorktree{dirty: true}
	lifecycle, _ := newLifecycle(newFakeRepository())

	dirty, err := application.NewWorkspaceDirty(lifecycle, worktrees).Execute(context.Background(), "ws-1")

	require.NoError(t, err)
	assert.True(t, dirty)
	assert.Equal(t, []string{"/repos/demo"}, worktrees.dirtyAsked)
}

// An unknown workspace is refused before git runs.
func TestWorkspaceDirtyOfUnknownWorkspaceIsRefused(t *testing.T) {
	worktrees := &fakeWorktree{}
	lifecycle, _ := newLifecycle(newFakeRepository())

	_, err := application.NewWorkspaceDirty(lifecycle, worktrees).Execute(context.Background(), "missing")

	assert.ErrorIs(t, err, werrors.WorkspaceNotFound(""))
	assert.Empty(t, worktrees.dirtyAsked)
}

// A failed check is an error for the caller, never a clean tree.
func TestWorkspaceDirtyPropagatesTheFailure(t *testing.T) {
	failure := errors.New("git broke")
	worktrees := &fakeWorktree{dirtyErr: failure}
	lifecycle, _ := newLifecycle(newFakeRepository())

	_, err := application.NewWorkspaceDirty(lifecycle, worktrees).Execute(context.Background(), "ws-1")

	assert.ErrorIs(t, err, failure)
}
