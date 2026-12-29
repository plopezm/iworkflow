//go:build unix

package codex

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A descendant of the fork that leaves its process group and keeps the stdio open must not hang the question: the answer
// ends, and Ask returns, once the fork has answered.
func TestBtwWithALingeringDescendantStillEnds(t *testing.T) {
	state, threadsDir, requestLog := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "requests.log")
	cwd := t.TempDir()
	chat := fakeChatIn(t, state, threadsDir, requestLog)
	_, mainThread := chatWithThread(t, chat, cwd)

	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, state, requestLog))
	sink := &btwSink{}
	done := make(chan error, 1)
	go func() {
		done <- btw.Ask(context.Background(), newTaskID(t), cwd, mainThread, questionOf(t, "eco hola DESCENDIENTE"), sink.add)
	}()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(btwLingerBound):
		t.Fatal("Ask hangs on a descendant of the fork that outlives it")
	}
	assert.Contains(t, sink.answer(), "eco: hola")
	assert.Equal(t, models.NewBtwDone(0), sink.last())
}

// btwLingerBound is how long Ask may take with a lingering descendant: the wait delay of the fork plus a margin.
const btwLingerBound = 15 * time.Second
