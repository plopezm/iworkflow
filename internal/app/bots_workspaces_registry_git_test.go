package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/gitx"
)

// A folder outside any repository is refused with git's own error kept, so the cause (for example "not a git repository") is not lost.
func TestBotWorkspaceRegistryKeepsGitsErrorOutsideARepository(t *testing.T) {
	_, err := (&botWorkspaceRegistry{}).ResolveRoot(context.Background(), t.TempDir())

	require.Error(t, err)
	var failed *gitx.FailedError
	require.True(t, errors.As(err, &failed), "git's error is in the chain: %v", err)
	assert.NotEmpty(t, failed.Stderr, "git explains why the folder is not a repository")
}
