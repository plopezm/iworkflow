package bots_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// A decision takes no effect unless its audit record is written, on the persistent store. A trigger makes every audit
// insert fail; while it does, the decision is refused, the request stays open and no grant appears. Once the trigger is
// gone the same decision is given again.
func TestDecisionWithoutItsAuditRecordTakesNoEffectPersistent(t *testing.T) {
	decisions := []struct {
		name     string
		decision guard.Decision
		allowed  bool
	}{
		{"allow once", guard.DecisionAllowOnce, true},
		{"allow always", guard.DecisionAllowAlways, true},
		{"deny", guard.DecisionDeny, false},
	}
	for _, tc := range decisions {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			handle := dbtest.New(t)
			store, err := persistence.NewPermissionStore(handle, &storeClock{}, &storeIDs{})
			require.NoError(t, err)
			root := t.TempDir()
			g, err := guard.NewGuard(guard.Config{
				Roots:   func(context.Context, string) (string, error) { return root, nil },
				Store:   store,
				Auditor: persistence.NewGuardAudit(handle),
				Clock:   &storeClock{},
			})
			require.NoError(t, err)
			outside := filepath.Join(t.TempDir(), "notes.txt")
			require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))
			req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: outside}
			var required *guard.PermissionRequiredError
			require.ErrorAs(t, g.Authorize(ctx, req), &required)
			id := required.PendingID

			_, err = handle.ExecContext(ctx, `CREATE TRIGGER refuse_audit BEFORE INSERT ON bot_guard_audit
				BEGIN SELECT RAISE(ABORT, 'audit refused'); END`)
			require.NoError(t, err)
			require.ErrorContains(t, g.Resolve(ctx, id, tc.decision, "pablo"), "audit refused")
			decided, err := store.ListDecided(ctx, 10)
			require.NoError(t, err)
			assert.Empty(t, decided, "a refused decision is not stored as decided")
			grants, err := store.ListGrants(ctx, 10)
			require.NoError(t, err)
			assert.Empty(t, grants, "a refused decision creates no grant")

			_, err = handle.ExecContext(ctx, "DROP TRIGGER refuse_audit")
			require.NoError(t, err)
			require.ErrorAs(t, g.Authorize(ctx, req), &required, "the request still asks the user")
			assert.Equal(t, id, required.PendingID, "it is the same open request")

			require.NoError(t, g.Resolve(ctx, id, tc.decision, "pablo"), "the decision can be given again")
			err = g.Authorize(ctx, req)
			if tc.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, guard.ErrDenied)
			}
		})
	}
}

// A decision whose context is already cancelled does not take effect either, and its retry works.
func TestCancelledDecisionTakesNoEffectAndCanBeRetried(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	store, err := persistence.NewPermissionStore(handle, &storeClock{}, &storeIDs{})
	require.NoError(t, err)
	root := t.TempDir()
	g, err := guard.NewGuard(guard.Config{
		Roots:   func(context.Context, string) (string, error) { return root, nil },
		Store:   store,
		Auditor: persistence.NewGuardAudit(handle),
		Clock:   &storeClock{},
	})
	require.NoError(t, err)
	outside := filepath.Join(t.TempDir(), "notes.txt")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: outside}
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, g.Authorize(ctx, req), &required)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, g.Resolve(cancelled, required.PendingID, guard.DecisionAllowAlways, "pablo"))
	require.ErrorAs(t, g.Authorize(ctx, req), &required, "still pending after the cancelled decision")
	require.NoError(t, g.Resolve(ctx, required.PendingID, guard.DecisionAllowAlways, "pablo"))
	require.NoError(t, g.Authorize(ctx, req))
}
