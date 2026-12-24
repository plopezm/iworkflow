package bots_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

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

// Every field of a command event is stored and read back unchanged: the run identity, the sandbox and the outcome of the
// run, its error text, the pending id of the decision and the command line the guard authorized (the target).
func TestEveryCommandEventFieldRoundTripsThroughTheTrail(t *testing.T) {
	ctx := context.Background()
	audit := persistence.NewGuardAudit(dbtest.New(t))
	when := time.Date(2026, 12, 23, 10, 0, 0, 123456789, time.UTC)
	full := guard.Event{
		Time: when, Actor: "bot1", Action: guard.ActionExec, Target: "git status --short",
		Outcome: guard.OutcomeRunFinished, Decision: guard.DecisionAllowAlways, DecidedBy: "pablo",
		PendingID: "pending-7", Err: errors.New("exit status 2: fatal: not a git repository"),
		RunID: "run-42", Sandboxed: true, ExitCode: 2, Duration: 1500 * time.Millisecond, TimedOut: true,
	}
	plain := guard.Event{Time: when.Add(time.Second), Actor: "bot1", Action: guard.ActionExec, Target: "ls", Outcome: guard.OutcomeRunStarted, RunID: "run-43"}
	require.NoError(t, audit.Record(ctx, full))
	require.NoError(t, audit.Record(ctx, plain))

	got, err := audit.List(ctx, 10)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assertSameEvent(t, full, got[0])
	assertSameEvent(t, plain, got[1])
	assert.Nil(t, got[1].Err, "no error stays no error")
}

// assertSameEvent compares every field of two events; the error by its text, the time by its instant.
func assertSameEvent(t *testing.T, want guard.Event, got guard.Event) {
	t.Helper()
	assert.True(t, want.Time.Equal(got.Time), "time: want %v got %v", want.Time, got.Time)
	assert.Equal(t, want.Actor, got.Actor)
	assert.Equal(t, want.Action, got.Action)
	assert.Equal(t, want.Target, got.Target)
	assert.Equal(t, want.Outcome, got.Outcome)
	assert.Equal(t, want.Decision, got.Decision)
	assert.Equal(t, want.DecidedBy, got.DecidedBy)
	assert.Equal(t, want.PendingID, got.PendingID)
	assert.Equal(t, errorText(want.Err), errorText(got.Err))
	assert.Equal(t, want.RunID, got.RunID)
	assert.Equal(t, want.Sandboxed, got.Sandboxed)
	assert.Equal(t, want.ExitCode, got.ExitCode)
	assert.Equal(t, want.Duration, got.Duration)
	assert.Equal(t, want.TimedOut, got.TimedOut)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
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
