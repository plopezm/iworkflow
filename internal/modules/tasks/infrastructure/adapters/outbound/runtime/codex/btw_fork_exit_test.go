//go:build unix

package codex

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A fork that exits without an answer while a descendant keeps its stdout open must not hang the question. Nothing cancels the
// question here: once the fork has exited, its pipe is closed, so Ask ends with a failure.
func TestBtwWhoseForkExitsWhileADescendantKeepsStdoutEnds(t *testing.T) {
	btw := NewBtwRuntimeAdapterWithCommand("sh", []string{"-c", "sleep 60 & exit 0"})
	sink := &btwSink{}
	done := make(chan error, 1)
	go func() {
		done <- btw.Ask(context.Background(), newTaskID(t), t.TempDir(), "thr-exited", questionOf(t, "hola"), sink.add)
	}()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(btwLingerBound):
		t.Fatal("Ask hangs on a descendant that keeps the stdout of a fork which already exited")
	}
	assert.True(t, sink.last().Kind.Terminal(), "the question ends with a terminal event")
}
