package di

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
)

// The module's guard keeps its requests, grants and audit trail in the main database: a decision made before a restart
// still allows the access after it, and the request and its trail are stored.
func TestNewGuardKeepsItsRequestsGrantsAndTrailInTheDatabase(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	root := t.TempDir()
	roots := func(context.Context, string) (string, error) { return root, nil }
	outside := filepath.Join(t.TempDir(), "notes.txt")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))
	req := guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: outside}

	first, _, _, err := newGuard(handle, roots, nil)
	require.NoError(t, err)
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, first.Authorize(ctx, req), &required, "an outside path asks the user first")

	assertCount(t, handle, "SELECT COUNT(*) FROM bot_permission_requests WHERE decision = ''", 1)
	assertCount(t, handle, "SELECT COUNT(*) FROM bot_guard_audit WHERE outcome = 'permission_requested'", 1)

	require.NoError(t, first.Resolve(ctx, required.PendingID, guard.DecisionAllowAlways, "user"))

	restarted, _, _, err := newGuard(handle, roots, nil)
	require.NoError(t, err)
	require.NoError(t, restarted.Authorize(ctx, req), "the permanent grant survives the restart")
	assertCount(t, handle, "SELECT COUNT(*) FROM bot_guard_audit WHERE outcome = 'resolved' AND decided_by = 'user'", 1)
	assertCount(t, handle, "SELECT COUNT(*) FROM bot_guard_audit WHERE outcome = 'granted_use'", 1)
}

// assertCount checks how many rows a query counts.
func assertCount(t *testing.T, handle *sql.DB, query string, want int) {
	t.Helper()
	var got int
	require.NoError(t, handle.QueryRowContext(context.Background(), query).Scan(&got))
	assert.Equal(t, want, got, query)
}
