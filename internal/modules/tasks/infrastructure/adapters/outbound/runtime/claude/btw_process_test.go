package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The guard is plain Go: these tests need no process, so they are deterministic on every platform.

func TestForkLeaderSignalsTheForkGroupWhileTheForkIsUnreaped(t *testing.T) {
	kills := 0
	leader := newForkLeader(func() error {
		kills++
		return nil
	})

	require.NoError(t, leader.signal())

	assert.Equal(t, 1, kills)
}

func TestForkLeaderNeverSignalsAfterTheForkIsReaped(t *testing.T) {
	kills := 0
	leader := newForkLeader(func() error {
		kills++
		return nil
	})

	leader.markReaped()
	require.NoError(t, leader.signal())

	// A reaped pid may already belong to another process group, so nothing is sent.
	assert.Equal(t, 0, kills)
}
