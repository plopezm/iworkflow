//go:build linux

package guard_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

func openFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	require.NoError(t, err)
	return len(entries)
}

func TestRunRefusesToStartAndLeaksNothingWhenDescriptorsCannotBeSealed(t *testing.T) {
	fx := newFixture(t)
	ex := buildExecutor(t, fx.g, fx.audit, identitySandbox())
	marker := fx.root + "/started"
	spec := command(fx, "touch "+marker)
	_, err := ex.Run(context.Background(), command(fx, "true")) // probes the sandbox before the count
	require.NoError(t, err)
	restore := guard.SetFDDirsForTest([]string{"/nonexistent-a", "/nonexistent-b"})
	t.Cleanup(restore)
	before := openFDs(t)

	for range 5 {
		_, err = ex.Run(context.Background(), spec)
		require.ErrorContains(t, err, "descriptors")
	}

	assert.NoFileExists(t, marker, "the command must not start")
	assert.Equal(t, before, openFDs(t), "the pipes of the refused runs are closed")
}
