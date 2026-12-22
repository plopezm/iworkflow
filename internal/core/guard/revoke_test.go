package guard_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// orderedStore records the order in which the grant is removed, so a test can compare it with the audit record.
type orderedStore struct {
	*guard.MemoryStore
	log *eventLog
}

func (s orderedStore) RevokeGrant(ctx context.Context, id string) (bool, error) {
	s.log.add("removed")
	return s.MemoryStore.RevokeGrant(ctx, id)
}

// orderedAuditor records revoke events in the same log as the store.
type orderedAuditor struct {
	inner *guard.MemoryAuditor
	log   *eventLog
}

func (a orderedAuditor) Record(ctx context.Context, event guard.Event) error {
	if event.Outcome == guard.OutcomeRevoked {
		a.log.add("audit:revoked")
	}
	return a.inner.Record(ctx, event)
}

type eventLog struct {
	mu    sync.Mutex
	items []string
}

func (l *eventLog) add(item string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items = append(l.items, item)
}

func (l *eventLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.items)
}

// grantOfOutside lets bot1 write the file outside its root for good, and returns the grant the user gave.
func grantOfOutside(t *testing.T, f fixture, g *guard.Guard) guard.Grant {
	t.Helper()
	ctx := context.Background()
	req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}
	id := pendingIDOf(t, g.Authorize(ctx, req))
	require.NoError(t, g.Resolve(ctx, id, guard.DecisionAllowAlways, "pablo"))
	grant, found, err := f.store.Find(ctx, "bot1", guard.ActionWrite, f.outside)
	require.NoError(t, err)
	require.True(t, found)
	return grant
}

// Revoking a grant is a decision of the user like any other: it takes no effect unless its audit record is written. While
// the record fails the grant stays, and the revoke can be given again once the trail works.
func TestRevokeWithoutItsAuditRecordTakesNoEffect(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var down atomic.Bool
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: f.store, Auditor: toggleAuditor{inner: f.audit, down: &down}, Clock: fixedClock{},
	})
	require.NoError(t, err)
	grant := grantOfOutside(t, f, g)

	down.Store(true)
	err = g.Revoke(ctx, grant.ID, "pablo")
	require.Error(t, err, "the revoke is refused when its record fails")
	assert.Contains(t, err.Error(), "audit")
	_, stillThere, err := f.store.Find(ctx, "bot1", guard.ActionWrite, f.outside)
	require.NoError(t, err)
	assert.True(t, stillThere, "the grant is still in force")

	down.Store(false)
	require.NoError(t, g.Revoke(ctx, grant.ID, "pablo"), "the revoke can be given again")
	_, stillThere, err = f.store.Find(ctx, "bot1", guard.ActionWrite, f.outside)
	require.NoError(t, err)
	assert.False(t, stillThere, "the grant is gone once the record is written")
	require.Error(t, g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: f.outside}),
		"the action asks the user again")
}

// The record comes before the removal: the trail never lacks the event of an effect that happened.
func TestRevokeRecordsBeforeTheGrantIsRemoved(t *testing.T) {
	f := newFixture(t)
	log := &eventLog{}
	store := orderedStore{MemoryStore: f.store, log: log}
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: store, Auditor: orderedAuditor{inner: f.audit, log: log}, Clock: fixedClock{},
	})
	require.NoError(t, err)
	grant := grantOfOutside(t, f, g)
	log.items = nil

	require.NoError(t, g.Revoke(context.Background(), grant.ID, "pablo"))
	assert.Equal(t, []string{"audit:revoked", "removed"}, log.all())
}

// The event names the grant's actor, action and target, and who revoked it.
func TestRevokeRecordsWhoRevokedWhatAndWhere(t *testing.T) {
	f := newFixture(t)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: f.store, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)
	grant := grantOfOutside(t, f, g)

	require.NoError(t, g.Revoke(context.Background(), grant.ID, "pablo"))
	events := f.audit.Events()
	last := events[len(events)-1]
	assert.Equal(t, guard.OutcomeRevoked, last.Outcome)
	assert.Equal(t, "bot1", last.Actor)
	assert.Equal(t, guard.ActionWrite, last.Action)
	assert.Equal(t, f.outside, last.Target)
	assert.Equal(t, "pablo", last.DecidedBy)
	assert.NoError(t, last.Err)
}

// A grant that does not exist is refused, and the refusal is recorded like any other failed decision.
func TestRevokeUnknownGrantIsRefusedAndRecorded(t *testing.T) {
	f := newFixture(t)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: f.store, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)

	err = g.Revoke(context.Background(), "no-such-grant", "pablo")
	require.Error(t, err)
	assert.True(t, errors.Is(err, guard.ErrGrantNotFound), "got %v", err)
	events := f.audit.Events()
	require.NotEmpty(t, events)
	assert.Equal(t, guard.OutcomeError, events[len(events)-1].Outcome)
}

// A revoke needs a grant id and the name of who makes it; without them nothing is looked up or recorded as done.
func TestRevokeNeedsAGrantIDAndADecider(t *testing.T) {
	f := newFixture(t)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: f.store, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)
	assert.ErrorIs(t, g.Revoke(context.Background(), "", "pablo"), guard.ErrInvalidRequest)
	assert.ErrorIs(t, g.Revoke(context.Background(), "id-1", "  "), guard.ErrInvalidRequest)
}
