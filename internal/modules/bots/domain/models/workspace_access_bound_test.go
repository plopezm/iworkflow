package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// TestBoundToKeepsTheRealPathTheAssignmentWasMadeAt: an assignment carries the real path of its workspace at the moment the user
// assigned it. An assignment that was never bound has none.
func TestBoundToKeepsTheRealPathTheAssignmentWasMadeAt(t *testing.T) {
	a, err := models.NewWorkspaceAccess("ws-1", true)
	require.NoError(t, err)

	bound, err := a.BoundTo("/home/u/alpha")

	require.NoError(t, err)
	assert.Equal(t, "ws-1", bound.WorkspaceID())
	assert.True(t, bound.Write())
	assert.Equal(t, "/home/u/alpha", bound.RealPath())
	assert.Empty(t, a.RealPath(), "an assignment that was never bound has no real path")
}

// TestBoundToRefusesAPathThatIsNotACleanAbsoluteRealPath: the recorded path is an absolute clean path with no NUL byte, and an
// empty one is refused too, since an empty path is the row of an assignment made before the path was recorded.
func TestBoundToRefusesAPathThatIsNotACleanAbsoluteRealPath(t *testing.T) {
	a, err := models.NewWorkspaceAccess("ws-1", false)
	require.NoError(t, err)
	for _, path := range []string{"", "relative/dir", "/home/u/../x", "/home/u/", "/home/u/a\x00b"} {
		_, err := a.BoundTo(path)
		assert.ErrorIs(t, err, berrors.ErrInvalidWorkspaceAccess, "%q is not a real path to record", path)
	}
}
