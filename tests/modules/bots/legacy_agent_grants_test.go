package bots_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// An always grant stored for an agent-starting scope predates the rule that such scopes take one-time answers only. It covers
// nothing, so the screen marks it as ignored and the user can still revoke it. An always grant for an integration write is not
// ignored.
func TestPermissionsScreenMarksAnAlwaysGrantForAnAgentStartAsIgnored(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	// An always grant names its scope only (see guard.ValidateGrant); the request carries the arguments digest.
	const startScope = "tasks:start:4f1c2b3a-0000-4000-8000-000000000001"
	startTarget, err := guard.ToolRequestTarget(startScope, []byte(`{"task_id":"x"}`))
	require.NoError(t, err)
	const writeScope = "integrations:github.create_issue:owner/repo"
	created := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	require.NoError(t, env.permStore.Save(ctx, guard.Grant{ID: "legacy-start", Actor: "helper", Action: guard.ActionTool, Target: startScope, Once: false, DecidedBy: "user", CreatedAt: created}))
	require.NoError(t, env.permStore.Save(ctx, guard.Grant{ID: "legacy-write", Actor: "helper", Action: guard.ActionTool, Target: writeScope, Once: false, DecidedBy: "user", CreatedAt: created}))

	var required *guard.PermissionRequiredError
	require.ErrorAs(t, env.guard.Authorize(ctx, guard.Request{Actor: "helper", Action: guard.ActionTool, Target: startTarget, Summary: "Start the task"}), &required, "the stored grant does not allow the start")

	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `data-permission-grant-ignored="legacy-start"`, "the start grant is marked as ignored")
	assert.Contains(t, body, `id="permission-grant-legacy-start-revoke"`, "the ignored grant can still be revoked")
	assert.NotContains(t, body, `data-permission-grant-ignored="legacy-write"`, "an integration write grant still allows")
}
