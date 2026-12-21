package guard_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/require"
)

var fixedNow time.Time = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

type fixedClock struct{}

func (fixedClock) Now() time.Time { return fixedNow }

type seqIDs struct {
	mu sync.Mutex
	n  int
}

func (s *seqIDs) NewID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return fmt.Sprintf("id-%d", s.n)
}

// fixture is one actor "bot1" rooted at data/bot1, with a sibling data/bot10 and an outside directory.
type fixture struct {
	base    string
	root    string
	inside  string
	outside string
	store   *guard.MemoryStore
	audit   *guard.MemoryAuditor
	g       *guard.Guard
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	base := realDir(t, t.TempDir())
	root := filepath.Join(base, "data", "bot1")
	mkdirs(t, root, filepath.Join(base, "data", "bot10"), filepath.Join(base, "outside"))
	writeFile(t, filepath.Join(root, "notes.txt"))
	writeFile(t, filepath.Join(base, "outside", "secret.txt"))
	writeFile(t, filepath.Join(base, "data", "bot10", "x.txt"))

	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	g, err := guard.NewGuard(guard.Config{
		Roots: func(_ context.Context, actor string) (string, error) {
			if actor == "bot1" {
				return root, nil
			}
			return "", errors.New("unknown actor")
		},
		Store:   store,
		Auditor: audit,
		Clock:   fixedClock{},
	})
	require.NoError(t, err)
	return fixture{
		base:    base,
		root:    root,
		inside:  filepath.Join(root, "notes.txt"),
		outside: filepath.Join(base, "outside", "secret.txt"),
		store:   store,
		audit:   audit,
		g:       g,
	}
}

func lastOutcome(t *testing.T, audit *guard.MemoryAuditor) guard.Outcome {
	t.Helper()
	events := audit.Events()
	require.NotEmpty(t, events)
	return events[len(events)-1].Outcome
}

func pendingIDOf(t *testing.T, err error) guard.PendingID {
	t.Helper()
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, err, &required)
	require.NotEmpty(t, required.PendingID)
	return required.PendingID
}

func TestAuthorizeInsideRootNeedsNoGrant(t *testing.T) {
	cases := []struct {
		name   string
		action guard.Action
		target func(f fixture) string
	}{
		{"read by relative path", guard.ActionRead, func(f fixture) string { return "notes.txt" }},
		{"write by absolute path", guard.ActionWrite, func(f fixture) string { return f.inside }},
		{"edit of a new file", guard.ActionEdit, func(f fixture) string { return "new/file.txt" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			err := f.g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: tc.action, Target: tc.target(f)})
			require.NoError(t, err)
			require.Equal(t, guard.OutcomeAllowedInside, lastOutcome(t, f.audit))
		})
	}
}

func TestAuthorizeOutsideRootAsksThenAllowsOnce(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside}

	err := f.g.Authorize(ctx, req)
	require.ErrorIs(t, err, guard.ErrPermissionRequired)
	id := pendingIDOf(t, err)
	require.Equal(t, guard.OutcomeRequested, lastOutcome(t, f.audit))

	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "pablo"))

	require.NoError(t, f.g.Authorize(ctx, req), "the one-time grant must allow the first use")
	require.Equal(t, guard.OutcomeGrantedUse, lastOutcome(t, f.audit))

	err = f.g.Authorize(ctx, req)
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "the one-time grant must not allow a second use")
	require.NotEqual(t, id, pendingIDOf(t, err), "a new request is created once the grant is spent")
}

func TestAuthorizeDenialIsRememberedAndNeverAllows(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}

	id := pendingIDOf(t, f.g.Authorize(ctx, req))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionDeny, "pablo"))

	err := f.g.Authorize(ctx, req)
	require.ErrorIs(t, err, guard.ErrDenied)
	require.NotErrorIs(t, err, guard.ErrPermissionRequired)
	require.Equal(t, guard.OutcomeDenied, lastOutcome(t, f.audit))
}

func TestAuthorizeOpenRequestIsNotDuplicated(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside}

	first := pendingIDOf(t, f.g.Authorize(ctx, req))
	second := pendingIDOf(t, f.g.Authorize(ctx, req))
	require.Equal(t, first, second)
}

func TestAuthorizeWithoutAnswerStaysDenied(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside}

	err := f.g.Authorize(ctx, req)
	require.ErrorIs(t, err, guard.ErrPermissionRequired)
	require.Error(t, f.g.Authorize(ctx, req))

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	other := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(f.base, "outside", "other.txt")}
	err = f.g.Authorize(cancelled, other)
	require.ErrorIs(t, err, context.Canceled)
	_, found, err := f.store.Pending(context.Background(), "bot1", guard.ActionRead, filepath.Join(f.base, "outside", "other.txt"))
	require.NoError(t, err)
	require.False(t, found, "a cancelled call must not create a pending request")
}

func TestAlwaysGrantCoversPathAndChildrenButNotSiblingsOrParents(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	dir := filepath.Join(f.base, "outside")
	id := pendingIDOf(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: dir}))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowAlways, "pablo"))

	cases := []struct {
		name    string
		target  string
		allowed bool
	}{
		{"the granted directory itself", dir, true},
		{"a file below it", filepath.Join(dir, "secret.txt"), true},
		{"a missing file below it", filepath.Join(dir, "deep", "new.txt"), true},
		{"a sibling that shares the name prefix", filepath.Join(f.base, "outside2", "x.txt"), false},
		{"the parent directory", f.base, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: tc.target})
			if tc.allowed {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, guard.ErrPermissionRequired)
		})
	}
}

func TestAlwaysGrantIsNotUsableByAnotherActorOrAction(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	require.NoError(t, f.store.Save(ctx, guard.Grant{
		ID: "g-always", Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(f.base, "outside"),
	}))

	err := f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside})
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "a read grant must not allow a write")
}

func TestSymlinkOutsideIsJudgedByItsRealTarget(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	link := filepath.Join(f.root, "link.txt")
	symlink(t, f.outside, link)

	err := f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: link})
	require.ErrorIs(t, err, guard.ErrPermissionRequired)
	require.Equal(t, f.outside, f.audit.Events()[0].Target, "the audit must record the real target, not the link")

	id := pendingIDOf(t, err)
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "pablo"))
	require.NoError(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: link}))
}

func TestAuthorizeRefusesMissingTailClimbingOutWithoutAsking(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	err := f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: "missing/../../../x.txt"})
	require.ErrorIs(t, err, guard.ErrDenied)
	require.ErrorIs(t, err, guard.ErrOutsideRoot)
	require.NotErrorIs(t, err, guard.ErrPermissionRequired)
	require.Equal(t, guard.OutcomeDenied, lastOutcome(t, f.audit))
}

func TestExecAndNetMatchCommandsExactly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	err := f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionExec, Target: "git status"})
	id := pendingIDOf(t, err)
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionAllowAlways, "pablo"))

	require.NoError(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionExec, Target: "git status"}))
	require.ErrorIs(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionExec, Target: "git status --porcelain"}), guard.ErrPermissionRequired)
	require.ErrorIs(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionExec, Target: "git"}), guard.ErrPermissionRequired)
}

func TestAuthorizeRejectsInvalidRequests(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		name string
		req  guard.Request
	}{
		{"empty actor", guard.Request{Actor: "", Action: guard.ActionRead, Target: "notes.txt"}},
		{"unknown action", guard.Request{Actor: "bot1", Action: "delete", Target: "notes.txt"}},
		{"empty target", guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: ""}},
		{"NUL target", guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "a\x00b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := f.g.Authorize(context.Background(), tc.req)
			require.ErrorIs(t, err, guard.ErrInvalidRequest)
			require.NotErrorIs(t, err, guard.ErrPermissionRequired)
			require.Equal(t, guard.OutcomeError, lastOutcome(t, f.audit))
		})
	}
}

func TestAuthorizeFailsClosedWhenRootIsUnknown(t *testing.T) {
	f := newFixture(t)
	err := f.g.Authorize(context.Background(), guard.Request{Actor: "stranger", Action: guard.ActionRead, Target: "notes.txt"})
	require.Error(t, err)
	require.NotErrorIs(t, err, guard.ErrPermissionRequired)
	require.Equal(t, guard.OutcomeError, lastOutcome(t, f.audit))
}

func TestResolveRejectsUnknownDecidedAndInvalidInput(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := pendingIDOf(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside}))

	require.ErrorIs(t, f.g.Resolve(ctx, "no-such-id", guard.DecisionDeny, "pablo"), guard.ErrPendingNotFound)
	require.ErrorIs(t, f.g.Resolve(ctx, id, "maybe", "pablo"), guard.ErrInvalidRequest)
	require.ErrorIs(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "  "), guard.ErrInvalidRequest)

	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionDeny, "pablo"))
	require.ErrorIs(t, f.g.Resolve(ctx, id, guard.DecisionAllowOnce, "pablo"), guard.ErrAlreadyDecided)
}

func TestEveryOutcomeIsAudited(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	require.NoError(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "notes.txt"}))
	id := pendingIDOf(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside}))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionDeny, "pablo"))
	require.ErrorIs(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside}), guard.ErrDenied)

	events := f.audit.Events()
	outcomes := make([]guard.Outcome, 0, len(events))
	for _, e := range events {
		outcomes = append(outcomes, e.Outcome)
	}
	require.Equal(t, []guard.Outcome{
		guard.OutcomeAllowedInside,
		guard.OutcomeRequested,
		guard.OutcomeResolved,
		guard.OutcomeDenied,
	}, outcomes)
	require.Equal(t, "pablo", events[2].DecidedBy)
	require.Equal(t, guard.DecisionDeny, events[2].Decision)
	require.Equal(t, fixedNow, events[0].Time)
}

// failingStore fails the chosen method and delegates the rest to a real store.
type failingStore struct {
	guard.PermissionStore
	fail string
	err  error
}

func (s failingStore) Find(ctx context.Context, actor string, action guard.Action, target string) (guard.Grant, bool, error) {
	if s.fail == "find" {
		return guard.Grant{}, false, s.err
	}
	return s.PermissionStore.Find(ctx, actor, action, target)
}

func (s failingStore) Consume(ctx context.Context, grantID string) (bool, error) {
	if s.fail == "consume" {
		return false, s.err
	}
	return s.PermissionStore.Consume(ctx, grantID)
}

func (s failingStore) Pending(ctx context.Context, actor string, action guard.Action, target string) (guard.PendingRequest, bool, error) {
	if s.fail == "pending" {
		return guard.PendingRequest{}, false, s.err
	}
	return s.PermissionStore.Pending(ctx, actor, action, target)
}

func (s failingStore) RequestPermission(ctx context.Context, req guard.Request) (guard.PendingID, error) {
	if s.fail == "request" {
		return "", s.err
	}
	return s.PermissionStore.RequestPermission(ctx, req)
}

func TestStoreErrorsFailClosed(t *testing.T) {
	storeErr := errors.New("database is locked")
	cases := []struct {
		name string
		fail string
		once bool
	}{
		{"find fails", "find", false},
		{"pending lookup fails", "pending", false},
		{"request fails", "request", false},
		{"consume of a one-time grant fails", "consume", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			if tc.once {
				require.NoError(t, f.store.Save(ctx, guard.Grant{
					ID: "g-once", Actor: "bot1", Action: guard.ActionRead, Target: f.outside, Once: true,
				}))
			}
			g, err := guard.NewGuard(guard.Config{
				Roots:   func(_ context.Context, _ string) (string, error) { return f.root, nil },
				Store:   failingStore{PermissionStore: f.store, fail: tc.fail, err: storeErr},
				Auditor: f.audit,
				Clock:   fixedClock{},
			})
			require.NoError(t, err)

			err = g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside})
			require.ErrorIs(t, err, storeErr)
			require.NotErrorIs(t, err, guard.ErrPermissionRequired)
			require.Equal(t, guard.OutcomeError, lastOutcome(t, f.audit))
		})
	}
}

func TestStoreErrorDoesNotBlockInsideRoot(t *testing.T) {
	f := newFixture(t)
	g, err := guard.NewGuard(guard.Config{
		Roots:   func(_ context.Context, _ string) (string, error) { return f.root, nil },
		Store:   failingStore{PermissionStore: f.store, fail: "find", err: errors.New("down")},
		Auditor: f.audit,
		Clock:   fixedClock{},
	})
	require.NoError(t, err)
	require.NoError(t, g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "notes.txt"}))
}

// failingAuditor always fails to record.
type failingAuditor struct{}

func (failingAuditor) Record(_ context.Context, _ guard.Event) error {
	return errors.New("audit sink unavailable")
}

func TestAuditFailureNeverTurnsDenialIntoAllow(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	g, err := guard.NewGuard(guard.Config{
		Roots:   func(_ context.Context, _ string) (string, error) { return f.root, nil },
		Store:   f.store,
		Auditor: failingAuditor{},
		Clock:   fixedClock{},
	})
	require.NoError(t, err)

	err = g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside})
	require.ErrorIs(t, err, guard.ErrPermissionRequired, "the decision must still be returned")
	require.Error(t, err)

	id := pendingIDOf(t, f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}))
	require.NoError(t, f.g.Resolve(ctx, id, guard.DecisionDeny, "pablo"))
	err = g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside})
	require.ErrorIs(t, err, guard.ErrDenied)
	require.Error(t, err)
}

func TestAuditFailureFailsClosedOnAllow(t *testing.T) {
	f := newFixture(t)
	g, err := guard.NewGuard(guard.Config{
		Roots:   func(_ context.Context, _ string) (string, error) { return f.root, nil },
		Store:   f.store,
		Auditor: failingAuditor{},
		Clock:   fixedClock{},
	})
	require.NoError(t, err)
	require.Error(t, g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "notes.txt"}))
}

func TestOneTimeGrantIsUsedExactlyOnceUnderConcurrency(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	require.NoError(t, f.store.Save(ctx, guard.Grant{
		ID: "g-once", Actor: "bot1", Action: guard.ActionRead, Target: f.outside, Once: true,
	}))

	const workers int = 50
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = f.g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: f.outside})
		}()
	}
	close(start)
	wg.Wait()

	allowed := 0
	for _, err := range errs {
		if err == nil {
			allowed++
			continue
		}
		require.ErrorIs(t, err, guard.ErrPermissionRequired)
	}
	require.Equal(t, 1, allowed, "a one-time grant must allow exactly one call")

	grantedUses := 0
	for _, e := range f.audit.Events() {
		if e.Outcome == guard.OutcomeGrantedUse {
			grantedUses++
		}
	}
	require.Equal(t, 1, grantedUses)
}

func TestCoversMatchesPathsAndExactValues(t *testing.T) {
	cases := []struct {
		name    string
		action  guard.Action
		granted string
		target  string
		want    bool
	}{
		{"same path", guard.ActionRead, "/data/bot1", "/data/bot1", true},
		{"child of grant", guard.ActionRead, "/data/bot1", "/data/bot1/x/y", true},
		{"sibling sharing a prefix", guard.ActionRead, "/data/bot1", "/data/bot10/x", false},
		{"parent of grant", guard.ActionRead, "/data/bot1/x", "/data/bot1", false},
		{"root covers everything", guard.ActionRead, "/", "/anything", true},
		{"non-clean target is refused", guard.ActionRead, "/data/bot1", "/data/bot1/../bot10", false},
		{"relative grant covers nothing", guard.ActionRead, "data", "data/x", false},
		{"exec matches exactly", guard.ActionExec, "git status", "git status", true},
		{"exec does not match a prefix", guard.ActionExec, "git", "git status", false},
		{"net matches exactly", guard.ActionNet, "https://a.example", "https://a.example/x", false},
		{"empty grant covers nothing", guard.ActionRead, "", "/x", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, guard.Covers(tc.action, tc.granted, tc.target))
		})
	}
}

func TestSaveRejectsInvalidGrants(t *testing.T) {
	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	ctx := context.Background()
	cases := []struct {
		name  string
		grant guard.Grant
	}{
		{"no id", guard.Grant{Actor: "bot1", Action: guard.ActionRead, Target: "/data/bot1"}},
		{"no actor", guard.Grant{ID: "g", Action: guard.ActionRead, Target: "/data/bot1"}},
		{"unknown action", guard.Grant{ID: "g", Actor: "bot1", Action: "delete", Target: "/data/bot1"}},
		{"relative path grant", guard.Grant{ID: "g", Actor: "bot1", Action: guard.ActionRead, Target: "data/bot1"}},
		{"unclean path grant", guard.Grant{ID: "g", Actor: "bot1", Action: guard.ActionRead, Target: "/data/bot1/../bot10"}},
		{"empty exec grant", guard.Grant{ID: "g", Actor: "bot1", Action: guard.ActionExec, Target: ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, store.Save(ctx, tc.grant), guard.ErrInvalidRequest)
		})
	}
}

func TestNewGuardRequiresEveryDependency(t *testing.T) {
	_, err := guard.NewGuard(guard.Config{})
	require.ErrorIs(t, err, guard.ErrInvalidConfig)

	_, err = guard.NewMemoryStore(nil, &seqIDs{})
	require.ErrorIs(t, err, guard.ErrInvalidConfig)
}
