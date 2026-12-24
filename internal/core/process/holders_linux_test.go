//go:build linux

package process

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A process that holds the write end of a pipe is found through the read end, wherever it is in the tree, and killed.
func TestTrackHoldersFindsAndKillsAProcessThatHoldsThePipe(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	holder := exec.Command("sleep", "60")
	holder.Stdout = w
	require.NoError(t, holder.Start())
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	require.NoError(t, w.Close())

	survivors := NewSurvivors()
	survivors.TrackHolders(r)

	assert.Equal(t, 1, survivors.Kill())
	// The holder is our own child, so it is a zombie until reaped: reap it, then it is gone for good.
	waited := make(chan error, 1)
	go func() { waited <- holder.Wait() }()
	select {
	case err := <-waited:
		assert.Error(t, err, "a killed process must not exit cleanly")
	case <-time.After(3 * time.Second):
		require.FailNow(t, "the process holding the pipe survived")
	}
}

// A pipe nobody holds yields nothing: the read end alone is not a holder, and this process is never listed.
func TestTrackHoldersIgnoresAPipeNobodyElseHolds(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	require.NoError(t, w.Close())

	survivors := NewSurvivors()
	survivors.TrackHolders(r)

	assert.Equal(t, 0, survivors.Kill())
}
