package bots_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// spentRestoreAuditor fails every record, as a sink that cannot be written does.
type spentRestoreAuditor struct{}

func (spentRestoreAuditor) Record(context.Context, guard.Event) error {
	return errors.New("audit sink unavailable")
}

// A call that spends an allow-once grant and whose audit record cannot be written puts the grant back in the real SQLite store, so
// the next call can use it. The grant is then spent once, by the call that runs.
func TestSpentOnceGrantIsRestoredWhenItsAuditRecordFails(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	target := outsideFile(t)
	id := env.requestFor(t, "helper", target)
	require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowOnce, "user"))
	req := guard.Request{Actor: "helper", Action: guard.ActionWrite, Target: target}

	failing, err := guard.NewGuard(guard.Config{
		Roots:   func(context.Context, string) (string, error) { return t.TempDir(), nil },
		Store:   env.permStore,
		Auditor: spentRestoreAuditor{},
		Clock:   screenClock{at: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)},
	})
	require.NoError(t, err)

	claimed, err := failing.AuthorizeClaim(ctx, req)
	require.Error(t, err, "the call does not run when its record cannot be written")
	assert.False(t, claimed, "the failed call is not reported as having spent the answer")
	assert.ErrorContains(t, err, "audit sink unavailable")
	assert.NotContains(t, err.Error(), "restore one-time grant", "the restore itself succeeded on the real store")

	_, found, err := env.permStore.Find(ctx, "helper", guard.ActionWrite, target)
	require.NoError(t, err)
	assert.True(t, found, "the one-time grant is back in the store after the failed call")

	claimed, err = env.guard.AuthorizeClaim(ctx, req)
	require.NoError(t, err, "the restored grant allows the next call")
	assert.True(t, claimed, "the next call spends it")

	var required *guard.PermissionRequiredError
	require.ErrorAs(t, env.guard.Authorize(ctx, req), &required, "the answer is spent once the call that ran used it")
}
