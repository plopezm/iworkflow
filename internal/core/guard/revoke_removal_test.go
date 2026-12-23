package guard_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// removalStore makes the removal of a grant fail, or report that nothing was removed, after the grant was looked up and
// its audit record written. Everything else is the real memory store.
type removalStore struct {
	*guard.MemoryStore
	err     error
	removed bool
}

func (s removalStore) RevokeGrant(context.Context, string) (bool, error) {
	return s.removed, s.err
}

// A removal that fails after its audit record was written is recorded again as an error, the grant stays, and the error
// reaches the caller.
func TestRevokeRemovalErrorAfterAuditIsRecordedAndKeepsTheGrant(t *testing.T) {
	f := newFixture(t)
	setup, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: f.store, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)
	grant := grantOfOutside(t, f, setup)

	failing := errors.New("disk is full")
	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: removalStore{MemoryStore: f.store, err: failing}, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)

	err = g.Revoke(context.Background(), grant.ID, "pablo")
	require.Error(t, err)
	assert.ErrorIs(t, err, failing, "the removal error reaches the caller: %v", err)
	events := f.audit.Events()
	require.NotEmpty(t, events)
	last := events[len(events)-1]
	assert.Equal(t, guard.OutcomeError, last.Outcome, "the trail shows that the revoke did not take effect")
	assert.Equal(t, grant.Target, last.Target)

	_, found, err := f.store.Find(context.Background(), "bot1", guard.ActionWrite, f.outside)
	require.NoError(t, err)
	assert.True(t, found, "the grant is still in force")
}

// A removal that reports nothing removed, after the audit record was written (the grant vanished in between), is an
// error that names the missing grant, and the trail records it as such.
func TestRevokeRemovalReportingNothingRemovedIsNotFoundAndRecorded(t *testing.T) {
	f := newFixture(t)
	setup, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: f.store, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)
	grant := grantOfOutside(t, f, setup)

	g, err := guard.NewGuard(guard.Config{
		Roots: func(context.Context, string) (string, error) { return f.root, nil },
		Store: removalStore{MemoryStore: f.store, removed: false}, Auditor: f.audit, Clock: fixedClock{},
	})
	require.NoError(t, err)

	err = g.Revoke(context.Background(), grant.ID, "pablo")
	require.Error(t, err)
	assert.ErrorIs(t, err, guard.ErrGrantNotFound, "got %v", err)
	events := f.audit.Events()
	require.NotEmpty(t, events)
	assert.Equal(t, guard.OutcomeError, events[len(events)-1].Outcome)
}
