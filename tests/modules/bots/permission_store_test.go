package bots_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// storeClock is a fixed clock; the store orders rows by the time it reports, so each call advances it.
type storeClock struct{ now atomic.Int64 }

func (c *storeClock) Now() time.Time {
	return time.Date(2026, 12, 23, 9, 0, 0, int(c.now.Add(1)), time.UTC)
}

type storeIDs struct{ n atomic.Int64 }

func (ids *storeIDs) NewID() string { return fmt.Sprintf("id-%d", ids.n.Add(1)) }

// newStore opens a permission store on a fresh migrated database and returns it with the database, so tests can build a
// second store on the same database to model a restart.
func newStore(t *testing.T) (*persistence.PermissionStore, *sql.DB) {
	t.Helper()
	handle := dbtest.New(t)
	store, err := persistence.NewPermissionStore(handle, &storeClock{}, &storeIDs{})
	require.NoError(t, err)
	return store, handle
}

func TestPermissionRequestIsDedupedWhileOpen(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: "/outside/a.txt"}

	first, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)
	second, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, first, second, "an open request for the same key is returned, not duplicated")

	open, err := store.ListOpen(ctx, 10)
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, first, open[0].ID)
	assert.True(t, open[0].Open())
}

func TestAllowOnceGrantIsConsumedExactlyOnce(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/outside/a.txt"})
	require.NoError(t, err)

	decided, err := store.Resolve(ctx, id, guard.DecisionAllowOnce, "user")
	require.NoError(t, err)
	assert.Equal(t, guard.DecisionAllowOnce, decided.Decision)
	assert.Equal(t, "user", decided.DecidedBy)

	grant, found, err := store.Find(ctx, "bot1", guard.ActionRead, "/outside/a.txt")
	require.NoError(t, err)
	require.True(t, found)
	assert.True(t, grant.Once)

	consumed, err := store.Consume(ctx, grant.ID)
	require.NoError(t, err)
	assert.True(t, consumed)
	again, err := store.Consume(ctx, grant.ID)
	require.NoError(t, err)
	assert.False(t, again, "a one-time grant is removed by its first use")

	_, found, err = store.Find(ctx, "bot1", guard.ActionRead, "/outside/a.txt")
	require.NoError(t, err)
	assert.False(t, found)
}

func TestAllowAlwaysGrantCoversTheDirectoryAndSurvivesUse(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionEdit, Target: "/data/shared"})
	require.NoError(t, err)
	_, err = store.Resolve(ctx, id, guard.DecisionAllowAlways, "user")
	require.NoError(t, err)

	grant, found, err := store.Find(ctx, "bot1", guard.ActionEdit, "/data/shared/notes/a.md")
	require.NoError(t, err)
	require.True(t, found, "a path grant covers everything under it")
	consumed, err := store.Consume(ctx, grant.ID)
	require.NoError(t, err)
	assert.False(t, consumed, "a permanent grant is never removed by use")

	_, found, err = store.Find(ctx, "bot1", guard.ActionEdit, "/data/shared2/a.md")
	require.NoError(t, err)
	assert.False(t, found, "a sibling that only shares a name prefix is not covered")
	_, found, err = store.Find(ctx, "bot2", guard.ActionEdit, "/data/shared/a.md")
	require.NoError(t, err)
	assert.False(t, found, "a grant belongs to its actor")
}

func TestDenyLeavesNoGrantAndCannotBeDecidedTwice(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionExec, Target: "rm -rf /"})
	require.NoError(t, err)

	decided, err := store.Resolve(ctx, id, guard.DecisionDeny, "user")
	require.NoError(t, err)
	assert.Equal(t, guard.DecisionDeny, decided.Decision)

	_, found, err := store.Find(ctx, "bot1", guard.ActionExec, "rm -rf /")
	require.NoError(t, err)
	assert.False(t, found, "a denial creates no grant")

	_, err = store.Resolve(ctx, id, guard.DecisionAllowAlways, "user")
	require.ErrorIs(t, err, guard.ErrAlreadyDecided, "a decided request cannot be allowed afterwards")
	_, found, err = store.Find(ctx, "bot1", guard.ActionExec, "rm -rf /")
	require.NoError(t, err)
	assert.False(t, found, "the refused second decision creates no grant either")
}

func TestResolveUnknownRequestIsNotFound(t *testing.T) {
	store, _ := newStore(t)
	_, err := store.Resolve(context.Background(), "missing", guard.DecisionAllowOnce, "user")
	require.ErrorIs(t, err, guard.ErrPendingNotFound)
}

func TestConcurrentResolveDecidesOnce(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionNet, Target: "api.example.com:443"})
	require.NoError(t, err)

	var wins atomic.Int64
	var losses atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.Resolve(ctx, id, guard.DecisionAllowOnce, "user"); err == nil {
				wins.Add(1)
			} else if errors.Is(err, guard.ErrAlreadyDecided) {
				losses.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int64(1), wins.Load(), "exactly one caller decides the request")
	assert.Equal(t, int64(7), losses.Load())
}

func TestConcurrentConsumeRemovesOneTimeGrantOnce(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/outside/x"})
	require.NoError(t, err)
	_, err = store.Resolve(ctx, id, guard.DecisionAllowOnce, "user")
	require.NoError(t, err)
	grant, found, err := store.Find(ctx, "bot1", guard.ActionRead, "/outside/x")
	require.NoError(t, err)
	require.True(t, found)

	var removed atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, err := store.Consume(ctx, grant.ID); err == nil && ok {
				removed.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int64(1), removed.Load(), "exactly one caller removes the one-time grant")
}

func TestPendingReturnsTheLatestRequestOfTheKey(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	req := guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: "/outside/b"}
	first, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)
	_, err = store.Resolve(ctx, first, guard.DecisionDeny, "user")
	require.NoError(t, err)
	second, err := store.RequestPermission(ctx, req)
	require.NoError(t, err)
	require.NotEqual(t, first, second, "a decided request does not block a new one for the same key")

	latest, found, err := store.Pending(ctx, "bot1", guard.ActionWrite, "/outside/b")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, second, latest.ID)
	assert.True(t, latest.Open())
}

func TestPendingRequestsAndGrantsSurviveARestart(t *testing.T) {
	ctx := context.Background()
	store, handle := newStore(t)
	openID, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/outside/open"})
	require.NoError(t, err)
	grantedID, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/outside/kept"})
	require.NoError(t, err)
	_, err = store.Resolve(ctx, grantedID, guard.DecisionAllowAlways, "user")
	require.NoError(t, err)

	// A new store on the same database is what the app builds after a restart.
	restarted, err := persistence.NewPermissionStore(handle, &storeClock{}, &storeIDs{})
	require.NoError(t, err)
	open, err := restarted.ListOpen(ctx, 10)
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, openID, open[0].ID, "the open request is still listed after a restart")
	_, found, err := restarted.Find(ctx, "bot1", guard.ActionRead, "/outside/kept/file")
	require.NoError(t, err)
	assert.True(t, found, "the permanent grant is still in force after a restart")
}

func TestRevokeGrantRemovesIt(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	id, err := store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: "/outside/r"})
	require.NoError(t, err)
	_, err = store.Resolve(ctx, id, guard.DecisionAllowAlways, "user")
	require.NoError(t, err)
	grants, err := store.ListGrants(ctx, 10)
	require.NoError(t, err)
	require.Len(t, grants, 1)

	removed, err := store.RevokeGrant(ctx, grants[0].ID)
	require.NoError(t, err)
	assert.True(t, removed)
	removed, err = store.RevokeGrant(ctx, grants[0].ID)
	require.NoError(t, err)
	assert.False(t, removed)
	_, found, err := store.Find(ctx, "bot1", guard.ActionRead, "/outside/r")
	require.NoError(t, err)
	assert.False(t, found)
}

func TestInvalidRequestsAndGrantsAreRefused(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)

	_, err := store.RequestPermission(ctx, guard.Request{Actor: "", Action: guard.ActionRead, Target: "/x"})
	require.ErrorIs(t, err, guard.ErrInvalidRequest)
	_, err = store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: "teleport", Target: "/x"})
	require.ErrorIs(t, err, guard.ErrInvalidRequest)
	_, err = store.RequestPermission(ctx, guard.Request{Actor: "bot1", Action: guard.ActionExec, Target: "a\x00b"})
	require.ErrorIs(t, err, guard.ErrInvalidRequest)

	err = store.Save(ctx, guard.Grant{ID: "g1", Actor: "bot1", Action: guard.ActionRead, Target: "relative/path", CreatedAt: time.Now()})
	require.ErrorIs(t, err, guard.ErrInvalidRequest, "a path grant must be a clean absolute path")
	err = store.Save(ctx, guard.Grant{ID: "g2", Actor: "bot1", Action: guard.ActionRead, Target: "/a/../b", CreatedAt: time.Now()})
	require.ErrorIs(t, err, guard.ErrInvalidRequest)
}

func TestSavedGrantIsFoundAndPreferredOverOneTime(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	require.NoError(t, store.Save(ctx, guard.Grant{ID: "once", Actor: "bot1", Action: guard.ActionWrite, Target: "/outside", Once: true, CreatedAt: time.Now()}))
	require.NoError(t, store.Save(ctx, guard.Grant{ID: "always", Actor: "bot1", Action: guard.ActionWrite, Target: "/outside", CreatedAt: time.Now()}))

	grant, found, err := store.Find(ctx, "bot1", guard.ActionWrite, "/outside/f")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "always", grant.ID, "a permanent grant is preferred over a one-time one")
}

func TestWebSettingsRoundTrip(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	web := persistence.NewWebSettings(handle)

	_, found, err := web.GetSearchSettings(ctx)
	require.NoError(t, err)
	assert.False(t, found, "no search provider until one is saved")

	require.NoError(t, web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "searxng", BaseURL: "http://127.0.0.1:8888", APIKey: ""}))
	require.NoError(t, web.SaveSearchSettings(ctx, outbound.SearchSettings{Provider: "brave", APIKey: "k-1"}))
	saved, found, err := web.GetSearchSettings(ctx)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, outbound.SearchSettings{Provider: "brave", APIKey: "k-1"}, saved, "a save replaces the single row")

	require.NoError(t, web.DeleteSearchSettings(ctx))
	_, found, err = web.GetSearchSettings(ctx)
	require.NoError(t, err)
	assert.False(t, found)
}

func TestFetchExceptionsArePerBotAndIdempotent(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	web := persistence.NewWebSettings(handle)
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p1", models.KindOpenAI, "k")))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "bot1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "bot2", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))

	api := outbound.FetchException{Host: "api.internal.example", Port: 8443}
	wide := outbound.FetchException{Host: "wiki.example", Port: 0}
	require.NoError(t, web.AddFetchException(ctx, "bot1", api))
	require.NoError(t, web.AddFetchException(ctx, "bot1", api), "adding an exception twice is a no-op")
	require.NoError(t, web.AddFetchException(ctx, "bot1", wide))

	got := web.AllowedFor(ctx, "bot1")
	assert.Equal(t, []outbound.FetchException{api, wide}, got, "ordered by host, then port")
	assert.Empty(t, web.AllowedFor(ctx, "bot2"), "an exception belongs to its bot only")

	require.NoError(t, web.DeleteFetchException(ctx, "bot1", api))
	err := web.DeleteFetchException(ctx, "bot1", api)
	require.ErrorIs(t, err, sql.ErrNoRows, "deleting a missing exception says so")
	assert.Equal(t, []outbound.FetchException{wide}, web.AllowedFor(ctx, "bot1"))
}

func TestFetchExceptionsGoWithTheirBot(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	web := persistence.NewWebSettings(handle)
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p1", models.KindOpenAI, "k")))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "bot1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))
	require.NoError(t, web.AddFetchException(ctx, "bot1", outbound.FetchException{Host: "wiki.example"}))

	require.NoError(t, repo.DeleteBot(ctx, "bot1"))
	assert.Empty(t, web.AllowedFor(ctx, "bot1"), "deleting a bot drops its exceptions (ON DELETE CASCADE)")
}

func TestStoredSearchWithoutSavedSettingsSaysNotConfigured(t *testing.T) {
	ctx := context.Background()
	search := tools.NewStoredSearch(persistence.NewWebSettings(dbtest.New(t)))
	_, err := search.Search(ctx, "go", 3)
	require.ErrorIs(t, err, tools.ErrSearchNotConfigured, "web_search without a saved provider fails with the reason")
}
