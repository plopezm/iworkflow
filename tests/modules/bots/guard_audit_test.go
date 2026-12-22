package bots_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// newAuditedGuard builds a guard whose permissions and audit trail live in a migrated database. The bot's directory is
// the returned root; a file outside it needs a permission.
func newAuditedGuard(t *testing.T) (*guard.Guard, *persistence.PermissionStore, *sql.DB, string) {
	t.Helper()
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
	return g, store, handle, root
}

// Every decision stays in the audit trail, even after the request that carried it is pruned: a new request for the same
// key drops the decided one from the request table, and the audit still names who decided and how.
func TestEveryGuardDecisionStaysInTheAuditTrail(t *testing.T) {
	ctx := context.Background()
	g, store, handle, _ := newAuditedGuard(t)
	outside := filepath.Join(t.TempDir(), "notes.txt")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: outside}

	var required *guard.PermissionRequiredError
	require.ErrorAs(t, g.Authorize(ctx, req), &required)
	require.NoError(t, g.Resolve(ctx, required.PendingID, guard.DecisionDeny, "user"))

	// A new request for the same key prunes the decided one from the request table (the store's own rule).
	_, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)
	decided, err := store.ListDecided(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, decided, "precondition: the decided request is gone from the request table")

	events, err := persistence.NewGuardAudit(handle).List(ctx, 100)
	require.NoError(t, err, "the trail is read back through a new handle, as after a restart")
	require.Len(t, events, 2)
	assert.Equal(t, guard.OutcomeRequested, events[0].Outcome)
	assert.Equal(t, "bot1", events[0].Actor)
	assert.Equal(t, outside, events[0].Target)
	assert.Equal(t, guard.OutcomeResolved, events[1].Outcome)
	assert.Equal(t, guard.DecisionDeny, events[1].Decision)
	assert.Equal(t, "user", events[1].DecidedBy)
}

// An audit write that fails keeps the guard fail-closed: an action that would be allowed is refused with the audit error.
func TestAuditWriteFailureKeepsTheGuardFailClosed(t *testing.T) {
	ctx := context.Background()
	g, _, handle, root := newAuditedGuard(t)
	inside := filepath.Join(root, "ok.txt")
	require.NoError(t, os.WriteFile(inside, []byte("x"), 0o600))
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: inside}
	require.NoError(t, g.Authorize(ctx, req), "precondition: a file inside the root is allowed")

	_, err := handle.ExecContext(ctx, "DROP TABLE bot_guard_audit")
	require.NoError(t, err)

	err = g.Authorize(ctx, req)
	require.Error(t, err, "without the audit record the action is not allowed")
	assert.ErrorContains(t, err, "record audit event")
}
