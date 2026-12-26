package di

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
)

// A data-changing HTTP request that the user must allow is stored like the other requests, in the main database, and it
// is still waiting after a restart. Its request is recorded with its method and URL.
func TestNewGuardKeepsHTTPRequestPermissionsInTheDatabase(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	roots := func(context.Context, string) (string, error) { return t.TempDir(), nil }
	req := guard.Request{Actor: "bot1", Action: guard.ActionHTTPRequest, Target: "POST https://api.example.com/items"}

	first, _, _, err := newGuard(handle, roots, nil)
	require.NoError(t, err)
	var required *guard.PermissionRequiredError
	require.ErrorAs(t, first.Authorize(ctx, req), &required, "a request the user must allow is stored")
	assertCount(t, handle, "SELECT COUNT(*) FROM bot_permission_requests WHERE action = 'http_request' AND target = 'POST https://api.example.com/items' AND decision = ''", 1)

	restarted, _, _, err := newGuard(handle, roots, nil)
	require.NoError(t, err)
	require.ErrorAs(t, restarted.Authorize(ctx, req), &required, "the request still waits after a restart")
	assertCount(t, handle, "SELECT COUNT(*) FROM bot_permission_requests WHERE action = 'http_request' AND decision = ''", 1)
}
