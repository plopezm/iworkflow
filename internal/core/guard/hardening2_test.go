package guard_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

func TestOpenRefusesAFileWithAnotherHardLink(t *testing.T) {
	fx := newFixture(t)
	link := filepath.Join(fx.root, "alias.txt")
	require.NoError(t, os.Link(fx.outside, link))

	_, err := guard.Open(fx.root, link, os.O_RDONLY, 0)

	require.ErrorIs(t, err, guard.ErrInvalidPath)
}

func TestOpenTruncateNeverTouchesASharedInode(t *testing.T) {
	fx := newFixture(t)
	link := filepath.Join(fx.root, "alias.txt")
	require.NoError(t, os.WriteFile(fx.outside, []byte("keep"), 0o600))
	require.NoError(t, os.Link(fx.outside, link))

	_, err := guard.Open(fx.root, link, os.O_WRONLY|os.O_TRUNC, 0)

	require.Error(t, err)
	data, readErr := os.ReadFile(fx.outside)
	require.NoError(t, readErr)
	assert.Equal(t, "keep", string(data), "the file outside the root keeps its content")
}

func TestOpenTruncatesAnUnsharedFile(t *testing.T) {
	fx := newFixture(t)
	require.NoError(t, os.WriteFile(fx.inside, []byte("old"), 0o600))

	file, err := guard.Open(fx.root, fx.inside, os.O_WRONLY|os.O_TRUNC, 0)

	require.NoError(t, err)
	require.NoError(t, file.Close())
	data, readErr := os.ReadFile(fx.inside)
	require.NoError(t, readErr)
	assert.Empty(t, data)
}

type movableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *movableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *movableClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestSandboxProbeIsRepeatedAfterItsTTLWithoutANewAuditRecord(t *testing.T) {
	fx := newFixture(t)
	sb := identitySandbox()
	clock := &movableClock{now: fixedNow}
	ex, err := guard.NewExecutor(guard.ExecConfig{
		Guard: fx.g, Auditor: fx.audit, Clock: clock, IDs: &seqIDs{}, Sandboxes: []guard.Sandbox{sb},
	})
	require.NoError(t, err)
	run := func() {
		_, runErr := ex.Run(context.Background(), command(fx, "true"))
		require.NoError(t, runErr)
	}

	run() // probe + run
	run() // cached: run only
	assert.Equal(t, int32(3), sb.n.Load())
	clock.advance(11 * time.Minute)
	run() // probe again + run

	assert.Equal(t, int32(5), sb.n.Load(), "the sandbox is probed again once the cached result is old")
	assert.Len(t, runEvents(fx.audit, guard.OutcomeSandboxReady), 1, "an unchanged result is not recorded again")
}

func TestMemoryStoreDropsADecidedRequestWhenTheSameKeyIsAskedAgain(t *testing.T) {
	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	ctx := context.Background()
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/etc/hosts"}

	first, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)
	_, err = store.Resolve(ctx, first, guard.DecisionDeny, "pablo")
	require.NoError(t, err)
	second, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)

	require.NotEqual(t, first, second)
	_, err = store.Resolve(ctx, first, guard.DecisionDeny, "pablo")
	require.ErrorIs(t, err, guard.ErrPendingNotFound, "the superseded decided request is gone")
	latest, ok, err := store.Pending(ctx, "bot1", guard.ActionRead, "/etc/hosts")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, second, latest.ID)
}
