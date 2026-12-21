package guard_test

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

func TestOpenNeverBlocksOnAFIFOAndRefusesIt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644))

	done := make(chan error, 1)
	go func() {
		file, err := guard.Open(root, "pipe", os.O_RDONLY, 0)
		if file != nil {
			_ = file.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		require.Error(t, err, "a FIFO is not a regular file and must be refused")
	case <-time.After(2 * time.Second):
		t.Fatal("Open blocked on a FIFO")
	}
}

func TestOpenStillOpensRegularFilesAndDirectories(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("hi"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(root, "sub"), 0o700))

	file, err := guard.Open(root, "a.txt", os.O_RDONLY, 0)
	require.NoError(t, err)
	require.NoError(t, file.Close())

	created, err := guard.Open(root, "sub/new.txt", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	require.NoError(t, err)
	require.NoError(t, created.Close())

	dir, err := guard.Open(root, "sub", os.O_RDONLY, 0)
	require.NoError(t, err)
	require.NoError(t, dir.Close())
}

// idsThenEmpty hands out one good id (the pending request) and then empty ones (the grant).
type idsThenEmpty struct{ used bool }

func (g *idsThenEmpty) NewID() string {
	if g.used {
		return ""
	}
	g.used = true
	return "pending-1"
}

func TestResolveFailureLeavesTheRequestOpenForARetry(t *testing.T) {
	t.Parallel()
	good := &seqIDs{}
	store, err := guard.NewMemoryStore(fixedClock{}, good)
	require.NoError(t, err)
	req := guard.Request{Actor: "bot-1", Action: guard.ActionRead, Target: "/out/secret"}
	id, err := store.RequestPermission(context.Background(), req)
	require.NoError(t, err)

	broken, err := guard.NewMemoryStore(fixedClock{}, &idsThenEmpty{})
	require.NoError(t, err)
	brokenID, err := broken.RequestPermission(context.Background(), req)
	require.NoError(t, err)
	_, err = broken.Resolve(context.Background(), brokenID, guard.DecisionAllowOnce, "user")
	require.Error(t, err)
	_, err = broken.Resolve(context.Background(), brokenID, guard.DecisionAllowOnce, "user")
	assert.NotErrorIs(t, err, guard.ErrAlreadyDecided, "a failed resolve must not consume the request")

	_, err = store.Resolve(context.Background(), id, guard.DecisionAllowOnce, "user")
	require.NoError(t, err)
}

func TestOpenGrantedRefusesAPathThatIsNotAlreadyReal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	target := filepath.Join(real, "a.txt")
	require.NoError(t, os.WriteFile(target, []byte("x"), 0o600))
	link := filepath.Join(real, "link")
	require.NoError(t, os.Symlink(target, link))

	file, err := guard.OpenGranted(target, os.O_RDONLY, 0)
	require.NoError(t, err)
	require.NoError(t, file.Close())

	_, err = guard.OpenGranted(link, os.O_RDONLY, 0)
	require.ErrorIs(t, err, guard.ErrInvalidPath, "a grant names the real path; a link in its place is a swap")
	err = guard.WriteGranted(link, []byte("y"), 0o600)
	require.ErrorIs(t, err, guard.ErrInvalidPath)
}
