package guard_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

func TestOpenRefusesToWriteAFileWithAnotherHardLink(t *testing.T) {
	fx := newFixture(t)
	link := filepath.Join(fx.root, "alias.txt")
	require.NoError(t, os.Link(fx.outside, link))

	_, err := guard.Open(fx.root, link, os.O_WRONLY, 0)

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

func TestOpenRefusesToReadAFileWithAnotherHardLink(t *testing.T) {
	fx := newFixture(t)
	outsideLink := filepath.Join(fx.root, "outside-alias.txt")
	require.NoError(t, os.Link(fx.outside, outsideLink))
	insideLink := filepath.Join(fx.root, "inside-alias.txt")
	require.NoError(t, os.Link(fx.inside, insideLink))

	for _, link := range []string{outsideLink, insideLink} {
		_, err := guard.Open(fx.root, link, os.O_RDONLY, 0)
		require.ErrorIs(t, err, guard.ErrHardLinked, "a read cannot tell where the other names are: %s", link)
		require.ErrorIs(t, err, guard.ErrInvalidPath)
		require.ErrorContains(t, err, "hard link", "the message tells the user why")
		require.ErrorContains(t, err, "Copy the file or remove the extra link")
	}
}

// flakySandbox passes its self-test until broken is set.
func flakySandbox(broken *atomic.Bool) *fakeSandbox {
	return &fakeSandbox{name: "flaky", wrap: func(_ int32, _ guard.Confinement, argv []string) ([]string, error) {
		if broken.Load() {
			return nil, errors.New("sandbox broke")
		}
		return argv, nil
	}}
}

func newClockedExecutor(t *testing.T, fx fixture, auditor guard.Auditor, clock guard.Clock, sb guard.Sandbox) *guard.Executor {
	t.Helper()
	ex, err := guard.NewExecutor(guard.ExecConfig{
		Guard: fx.g, Auditor: auditor, Clock: clock, IDs: &seqIDs{}, Sandboxes: []guard.Sandbox{sb},
	})
	require.NoError(t, err)
	return ex
}

func TestSandboxThatBreaksIsDowngradedAuditedAndRecovers(t *testing.T) {
	fx := newFixture(t)
	var broken atomic.Bool
	clock := &movableClock{now: fixedNow}
	ex := newClockedExecutor(t, fx, fx.audit, clock, flakySandbox(&broken))
	ctx := context.Background()

	_, err := ex.Run(ctx, command(fx, "true"))
	require.NoError(t, err)
	broken.Store(true)
	clock.advance(11 * time.Minute)
	_, err = ex.Run(ctx, command(fx, "true"))
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, err, &required, "without a sandbox the command needs a grant")
	_, err = ex.Run(ctx, command(fx, "true"))
	require.ErrorAs(t, err, &required)
	assert.Len(t, runEvents(fx.audit, guard.OutcomeSandboxUnavailable), 1, "the downgrade is recorded once")

	broken.Store(false)
	clock.advance(2 * time.Minute) // past the shorter retry time for "no sandbox"
	_, err = ex.Run(ctx, command(fx, "true"))
	require.NoError(t, err)
	assert.Len(t, runEvents(fx.audit, guard.OutcomeSandboxReady), 2, "the recovery is recorded")
}

func TestFailedAuditOfAChangedProbeIsRetriedOnTheNextRun(t *testing.T) {
	fx := newFixture(t)
	var broken atomic.Bool
	clock := &movableClock{now: fixedNow}
	ex := newClockedExecutor(t, fx, auditFailsOn{inner: fx.audit, outcome: guard.OutcomeSandboxUnavailable}, clock, flakySandbox(&broken))
	ctx := context.Background()
	_, err := ex.Run(ctx, command(fx, "true"))
	require.NoError(t, err)
	broken.Store(true)
	clock.advance(11 * time.Minute)
	_, err = ex.Run(ctx, command(fx, "true"))
	require.ErrorContains(t, err, "disk full", "the changed result cannot be recorded")
	broken.Store(false)

	_, err = ex.Run(ctx, command(fx, "true"))

	require.NoError(t, err, "the unrecorded result was not cached, so the next run probes again and finds the sandbox")
}

func TestConcurrentRunsAcrossTheTTLRecordOneProbe(t *testing.T) {
	fx := newFixture(t)
	var broken atomic.Bool
	clock := &movableClock{now: fixedNow}
	ex := newClockedExecutor(t, fx, fx.audit, clock, flakySandbox(&broken))
	_, err := ex.Run(context.Background(), command(fx, "true"))
	require.NoError(t, err)
	clock.advance(11 * time.Minute)

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, runErr := ex.Run(context.Background(), command(fx, "true"))
			assert.NoError(t, runErr)
		}()
	}
	wg.Wait()

	assert.Len(t, runEvents(fx.audit, guard.OutcomeSandboxReady), 1)
}

func TestMemoryStoreKeepsOpenRequestsAndDropsTheOldestDecidedOnes(t *testing.T) {
	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	ctx := context.Background()
	target := func(i int) string { return fmt.Sprintf("/data/%04d", i) }
	for i := range 1100 {
		id, reqErr := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: target(i)})
		require.NoError(t, reqErr)
		_, reqErr = store.Resolve(ctx, id, guard.DecisionDeny, "pablo")
		require.NoError(t, reqErr)
	}
	open, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/data/open"})
	require.NoError(t, err)

	_, oldestKept, err := store.Pending(ctx, "bot1", guard.ActionRead, target(0))
	require.NoError(t, err)
	_, newestKept, err := store.Pending(ctx, "bot1", guard.ActionRead, target(1099))
	require.NoError(t, err)
	_, err = store.Resolve(ctx, open, guard.DecisionDeny, "pablo")

	assert.False(t, oldestKept, "the oldest decided request is dropped past the cap")
	assert.True(t, newestKept, "recent decisions stay")
	require.NoError(t, err, "an open request is never dropped")
}

// hookedSandbox runs a command through unchanged, and lets the test act on the first call after it arms a hook.
type hookedSandbox struct {
	*fakeSandbox
	hook atomic.Pointer[func()]
}

func newHookedSandbox() *hookedSandbox {
	h := &hookedSandbox{}
	h.fakeSandbox = &fakeSandbox{name: "hooked", wrap: func(_ int32, _ guard.Confinement, argv []string) ([]string, error) {
		if hook := h.hook.Swap(nil); hook != nil {
			(*hook)()
		}
		return argv, nil
	}}
	return h
}

func (h *hookedSandbox) onNextWrap(f func()) { h.hook.Store(&f) }

func TestARefreshThatHangsDoesNotBlockOtherRuns(t *testing.T) {
	fx := newFixture(t)
	sb := newHookedSandbox()
	clock := &movableClock{now: fixedNow}
	ex := newClockedExecutor(t, fx, fx.audit, clock, sb)
	_, err := ex.Run(context.Background(), command(fx, "true"))
	require.NoError(t, err)
	clock.advance(11 * time.Minute)
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	releaseRefresh := func() { releaseOnce.Do(func() { close(release) }) }
	// A failing assertion must not leave the refreshing goroutine blocked on the hook.
	t.Cleanup(releaseRefresh)
	sb.onNextWrap(func() {
		close(entered)
		<-release
	})
	refreshed := make(chan error, 1)
	go func() {
		_, runErr := ex.Run(context.Background(), command(fx, "true"))
		refreshed <- runErr
	}()
	<-entered

	other := make(chan error, 1)
	go func() {
		_, runErr := ex.Run(context.Background(), command(fx, "true"))
		other <- runErr
	}()

	select {
	case runErr := <-other:
		require.NoError(t, runErr)
	case <-time.After(3 * time.Second):
		t.Fatal("a run waited for the refresh that hangs")
	}
	releaseRefresh()
	require.NoError(t, <-refreshed)
}

func TestAPanicDuringARefreshDoesNotStopLaterRefreshes(t *testing.T) {
	fx := newFixture(t)
	var broken atomic.Bool
	flaky := flakySandbox(&broken)
	panicking := &hookedSandbox{fakeSandbox: flaky}
	var panicNext atomic.Bool
	inner := flaky.wrap
	flaky.wrap = func(n int32, conf guard.Confinement, argv []string) ([]string, error) {
		if panicNext.CompareAndSwap(true, false) {
			panic("sandbox bug")
		}
		return inner(n, conf, argv)
	}
	clock := &movableClock{now: fixedNow}
	ex := newClockedExecutor(t, fx, fx.audit, clock, panicking)
	ctx := context.Background()
	_, err := ex.Run(ctx, command(fx, "true"))
	require.NoError(t, err)

	clock.advance(11 * time.Minute)
	panicNext.Store(true)
	require.Panics(t, func() { _, _ = ex.Run(ctx, command(fx, "true")) })

	// If the panic had left the refresh flag set, this run would keep the old sandbox and succeed.
	broken.Store(true)
	clock.advance(11 * time.Minute)
	_, err = ex.Run(ctx, command(fx, "true"))
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, err, &required, "the refresh ran again and found the sandbox broken")
}

func TestOpenRefusesEveryWriteFlagOnAHardLinkedFileAndLeavesItIntact(t *testing.T) {
	flags := map[string]int{
		"O_WRONLY":          os.O_WRONLY,
		"O_RDWR":            os.O_RDWR,
		"O_APPEND":          os.O_WRONLY | os.O_APPEND,
		"O_CREATE":          os.O_WRONLY | os.O_CREATE,
		"O_TRUNC":           os.O_WRONLY | os.O_TRUNC,
		"O_RDWR|O_TRUNC":    os.O_RDWR | os.O_TRUNC,
		"O_RDONLY|O_CREATE": os.O_RDONLY | os.O_CREATE,
		"O_RDONLY|O_TRUNC":  os.O_RDONLY | os.O_TRUNC,
	}
	for name, flag := range flags {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			require.NoError(t, os.WriteFile(fx.outside, []byte("keep"), 0o600))
			link := filepath.Join(fx.root, "alias.txt")
			require.NoError(t, os.Link(fx.outside, link))

			file, err := guard.Open(fx.root, link, flag, 0o600)

			require.ErrorIs(t, err, guard.ErrHardLinked)
			assert.Nil(t, file)
			data, readErr := os.ReadFile(fx.outside)
			require.NoError(t, readErr)
			assert.Equal(t, "keep", string(data), "the shared file is not truncated or written")
		})
	}
}
