package di_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// The detail of a call is stored with its pending request and read back for the permissions screen, the same bytes, and it
// stays with the request once the user has decided it.
func TestToolDetailIsStoredWithThePendingRequestAndReadBack(t *testing.T) {
	e := newToolEnv(t)
	detail := "{\n  \"body\": \"line one\\nline two \\u202e end\",\n  \"title\": \"Fix login\"\n}"
	call := e.call(issueScope, issueArgs)
	call.Detail = detail

	_, err := e.module.ToolGate.Run(e.ctx, call, func(context.Context) (string, error) { e.ran++; return issueResult, nil })
	id := pendingOf(t, err)

	view, err := e.module.ListPermissions.Execute(e.ctx)
	require.NoError(t, err)
	require.Len(t, view.Open, 1)
	assert.Equal(t, detail, view.Open[0].Detail, "the open request shows the detail it was made with")

	e.decide(t, id, outbound.DecisionAllowOnce)
	view, err = e.module.ListPermissions.Execute(e.ctx)
	require.NoError(t, err)
	require.Len(t, view.Decided, 1)
	assert.Equal(t, detail, view.Decided[0].Detail, "the decided request keeps its detail")
}

// A detail above the limit is refused by the gate before anything is stored or notified: the action does not run.
func TestToolDetailOverTheLimitStoresNothing(t *testing.T) {
	e := newToolEnv(t)
	call := e.call(issueScope, issueArgs)
	call.Detail = strings.Repeat("d", guard.MaxDetailBytes+1)

	_, err := e.module.ToolGate.Run(e.ctx, call, func(context.Context) (string, error) { e.ran++; return issueResult, nil })

	assert.ErrorIs(t, err, berrors.ErrInvalidToolCall)
	assert.Equal(t, 0, e.ran)
	assert.Empty(t, e.notes(t))
	view, err := e.module.ListPermissions.Execute(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, view.Open)
}
