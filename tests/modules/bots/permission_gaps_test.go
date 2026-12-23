package bots_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Every active grant is listed, so an old one can still be revoked. The screen does not stop at a fixed number of them.
func TestPermissionsScreenListsEveryActiveGrant(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	dir := t.TempDir()
	const grants = 60
	for i := range grants {
		id := env.requestFor(t, "helper", filepath.Join(dir, fmt.Sprintf("f%02d.txt", i)))
		require.NoError(t, env.guard.Resolve(ctx, id, guard.DecisionAllowAlways, "user"))
	}

	rec := env.do(t, http.MethodGet, "/bots/permissions/panel", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, grants, strings.Count(rec.Body.String(), `data-permission-grant="`), "each grant of the user is listed")
}

// The book turns the guard's failures into the errors of the bots, so the screens can tell a missing request from a
// decided one and from a grant that does not exist.
func TestPermissionBookMapsGuardFailuresToTheBotsErrors(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	book, err := persistence.NewPermissionBook(env.permStore, env.guard)
	require.NoError(t, err)

	assert.ErrorIs(t, book.Decide(ctx, "no-such-request", outbound.DecisionDeny, "user"), berrors.ErrPermissionNotFound)
	assert.ErrorIs(t, book.Revoke(ctx, "no-such-grant", "user"), berrors.ErrGrantNotFound)

	id := env.requestFor(t, "helper", outsideFile(t))
	require.NoError(t, book.Decide(ctx, string(id), outbound.DecisionDeny, "user"))
	assert.ErrorIs(t, book.Decide(ctx, string(id), outbound.DecisionAllowOnce, "user"), berrors.ErrPermissionDecided)
}

// A storage failure is not reported as a missing request: the error stays a storage error.
func TestPermissionBookReportsAStorageFailureAsItIs(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	book, err := persistence.NewPermissionBook(env.permStore, env.guard)
	require.NoError(t, err)
	id := env.requestFor(t, "helper", outsideFile(t))
	_, err = env.db.ExecContext(ctx, "DROP TABLE bot_permission_requests")
	require.NoError(t, err)

	err = book.Decide(ctx, string(id), outbound.DecisionDeny, "user")
	require.Error(t, err)
	assert.NotErrorIs(t, err, berrors.ErrPermissionNotFound, "a storage failure is not a missing request")
	assert.ErrorContains(t, err, "no such table")
}

// Changing only the scheme of the search address (https to http) is another endpoint: the stored key does not follow it.
// A key typed again goes with the new address.
func TestSchemeOnlyChangeOfSearchAddressDoesNotKeepTheStoredKey(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	rec := env.do(t, http.MethodPost, state.WebSavePath, url.Values{
		"provider": {"tavily"}, "base_url": {"https://api.tavily.example/v1"}, "api_key": {"tvly-stored"},
	})
	require.Equal(t, http.StatusOK, rec.Code)

	rec = env.do(t, http.MethodPost, state.WebSavePath, url.Values{
		"provider": {"tavily"}, "base_url": {"http://api.tavily.example/v1"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "the stored key would be sent to another endpoint", "the change is refused")
	settings, found, err := env.web.GetSearchSettings(ctx)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "https://api.tavily.example/v1", settings.BaseURL, "the saved address is unchanged")
	assert.Equal(t, "tvly-stored", settings.APIKey, "the saved key is unchanged")

	rec = env.do(t, http.MethodPost, state.WebSavePath, url.Values{
		"provider": {"tavily"}, "base_url": {"http://api.tavily.example/v1"}, "api_key": {"tvly-typed"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	settings, found, err = env.web.GetSearchSettings(ctx)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "http://api.tavily.example/v1", settings.BaseURL)
	assert.Equal(t, "tvly-typed", settings.APIKey, "a key typed again goes with the new address")
}
