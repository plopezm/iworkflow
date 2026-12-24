//go:build unix

package guard_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteFileAtomicRefusesAnExistingNonRegularFile(t *testing.T) {
	root := writeDir(t)
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600))

	require.Error(t, guard.WriteFileAtomic(root, "pipe", []byte("x"), 0o644))
	assert.Equal(t, []string{"pipe"}, dirNames(t, root))
}

func TestOpenGrantedRefusesAFifoWithoutBlocking(t *testing.T) {
	outside := writeDir(t)
	fifo := filepath.Join(outside, "pipe")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))

	done := make(chan error, 1)
	go func() {
		file, err := guard.OpenGranted(fifo, os.O_RDONLY, 0)
		if file != nil {
			_ = file.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		require.ErrorIs(t, err, guard.ErrInvalidPath)
	case <-time.After(5 * time.Second):
		t.Fatal("OpenGranted blocked on a FIFO")
	}
}
