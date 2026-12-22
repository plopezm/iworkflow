package bots_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// A storage failure while a grant is written is reported as the storage failure it is, not as a bad request. The
// underlying error stays in the chain.
func TestGrantWriteFailureIsNotReportedAsAnInvalidRequest(t *testing.T) {
	ctx := context.Background()
	store, handle := newStore(t)
	_, err := handle.ExecContext(ctx, "DROP TABLE bot_permission_grants")
	require.NoError(t, err)

	err = store.Save(ctx, guard.Grant{
		ID: "g1", Actor: "bot1", Action: guard.ActionRead, Target: "/outside/a.txt", Once: true, CreatedAt: time.Now(),
	})
	require.Error(t, err)
	assert.NotErrorIs(t, err, guard.ErrInvalidRequest, "a storage failure is not a bad request")
	assert.ErrorContains(t, err, "no such table", "the storage error stays in the chain")
}
