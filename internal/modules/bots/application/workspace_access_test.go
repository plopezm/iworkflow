package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

var testPolicy = models.WorkspacePolicy{DataDir: "/home/u/.iworkflow", Home: "/home/u"}

// fakeAccess is an in-memory assignment store: one list per bot.
type fakeAccess struct {
	byBot map[string][]models.WorkspaceAccess
	fail  error
}

func (f *fakeAccess) ListWorkspaceAccess(_ context.Context, botID string) ([]models.WorkspaceAccess, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	return append([]models.WorkspaceAccess(nil), f.byBot[botID]...), nil
}

func (f *fakeAccess) ReplaceWorkspaceAccess(_ context.Context, botID string, access []models.WorkspaceAccess) error {
	if f.fail != nil {
		return f.fail
	}
	if f.byBot == nil {
		f.byBot = map[string][]models.WorkspaceAccess{}
	}
	f.byBot[botID] = append([]models.WorkspaceAccess(nil), access...)
	return nil
}

// fakeCatalog lists fixed workspaces.
type fakeCatalog struct {
	refs []outbound.WorkspaceRef
	fail error
}

func (c *fakeCatalog) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	if c.fail != nil {
		return nil, c.fail
	}
	return c.refs, nil
}

// access is an assignment that was never bound to a real path, as a form sends it.
func access(t *testing.T, id string, write bool) models.WorkspaceAccess {
	t.Helper()
	a, err := models.NewWorkspaceAccess(id, write)
	require.NoError(t, err)
	return a
}

// bound is an assignment stored with the real path it was made at.
func bound(t *testing.T, id string, write bool, realPath string) models.WorkspaceAccess {
	t.Helper()
	a, err := access(t, id, write).BoundTo(realPath)
	require.NoError(t, err)
	return a
}

// TestGrantedResolvesTheCurrentPathsAndSkipsWhatIsGone: a grant needs the workspace to be registered, still at the real path
// recorded when it was assigned, and that path to be givable. A deleted workspace, a moved one and one whose folder now leads
// elsewhere grant nothing.
func TestGrantedResolvesTheCurrentPathsAndSkipsWhatIsGone(t *testing.T) {
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{
		"b1": {
			bound(t, "ws-b", true, "/home/u/b"),
			bound(t, "ws-a", false, "/home/u/a"),
			bound(t, "ws-deleted", true, "/home/u/gone"),
			bound(t, "ws-moved", true, "/home/u/old"),
			bound(t, "ws-replaced", true, "/home/u/r"),
		},
	}}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{
		{ID: "ws-a", Name: "A", Path: "/home/u/a"},
		{ID: "ws-b", Name: "B", Path: "/home/u/b"},
		{ID: "ws-moved", Name: "M", Path: "/home/u/.iworkflow/moved"},
		{ID: "ws-replaced", Name: "R", Path: "/private/q"},
	}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	granted, err := uc.Granted(context.Background(), "b1")

	require.NoError(t, err)
	assert.Equal(t, []models.GrantedWorkspace{
		{WorkspaceID: "ws-a", Name: "A", Path: "/home/u/a", Write: false},
		{WorkspaceID: "ws-b", Name: "B", Path: "/home/u/b", Write: true},
	}, granted)
}

// TestGrantedSkipsAnAssignmentWithoutARecordedRealPath: the rows made before the real path was recorded grant nothing until the
// user assigns the workspace again, even when its folder is still where it was.
func TestGrantedSkipsAnAssignmentWithoutARecordedRealPath(t *testing.T) {
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {access(t, "ws-legacy", true)}}}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-legacy", Name: "L", Path: "/home/u/legacy"}}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	granted, err := uc.Granted(context.Background(), "b1")

	require.NoError(t, err)
	assert.Empty(t, granted)
}

func TestGrantedIsEmptyWithoutAssignmentsOrCatalog(t *testing.T) {
	ctx := context.Background()
	none := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{
		Access: &fakeAccess{}, Catalog: &fakeCatalog{}, Policy: testPolicy,
	})
	granted, err := none.Granted(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, granted)

	noCatalog := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{
		Access: &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {bound(t, "ws-a", true, "/home/u/a")}}}, Policy: testPolicy,
	})
	granted, err = noCatalog.Granted(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, granted, "without a catalog no workspace can be seen")
}

func TestGrantedFailsWhenTheCatalogFails(t *testing.T) {
	catalogErr := errors.New("workspaces unreadable")
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{
		Access:  &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {bound(t, "ws-a", false, "/home/u/a")}}},
		Catalog: &fakeCatalog{fail: catalogErr}, Policy: testPolicy,
	})
	_, err := uc.Granted(context.Background(), "b1")
	require.ErrorIs(t, err, catalogErr, "an unreadable catalog is an error, never an empty grant that hides it")
}

func TestCheckRefusesAnUnknownOrRefusedWorkspace(t *testing.T) {
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{
		{ID: "ws-a", Name: "A", Path: "/home/u/a"},
		{ID: "ws-home", Name: "Home", Path: "/home/u"},
	}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: &fakeAccess{}, Catalog: catalog, Policy: testPolicy})
	ctx := context.Background()

	require.NoError(t, uc.Check(ctx, []models.WorkspaceAccess{access(t, "ws-a", true)}))
	assert.ErrorIs(t, uc.Check(ctx, []models.WorkspaceAccess{access(t, "ws-gone", false)}), berrors.ErrWorkspaceNotFound)
	assert.ErrorIs(t, uc.Check(ctx, []models.WorkspaceAccess{access(t, "ws-home", false)}), berrors.ErrWorkspaceRefused,
		"the home folder cannot be given to a bot")
}

// TestReplaceBindsEachAssignmentToTheRealPathItResolvesTo: an accepted assignment records, for each workspace, the real path the
// catalog reports at that moment. That is the path the grant will need on every later use.
func TestReplaceBindsEachAssignmentToTheRealPathItResolvesTo(t *testing.T) {
	store := &fakeAccess{}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-a", Name: "A", Path: "/home/u/a"}}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	require.NoError(t, uc.Replace(context.Background(), "b1", []models.WorkspaceAccess{access(t, "ws-a", true)}))

	assert.Equal(t, []models.WorkspaceAccess{bound(t, "ws-a", true, "/home/u/a")}, store.byBot["b1"])
}

// TestReplaceStoresTheCheckedAssignmentsAndKeepsTheStoreWhenRefused: a refused list changes nothing; an accepted one replaces
// the bot's assignments.
func TestReplaceStoresTheCheckedAssignmentsAndKeepsTheStoreWhenRefused(t *testing.T) {
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {bound(t, "ws-a", false, "/home/u/a")}}}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-a", Name: "A", Path: "/home/u/a"}, {ID: "ws-b", Name: "B", Path: "/home/u/b"}}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})
	ctx := context.Background()

	err := uc.Replace(ctx, "b1", []models.WorkspaceAccess{access(t, "ws-b", true), access(t, "ws-gone", false)})
	require.ErrorIs(t, err, berrors.ErrWorkspaceNotFound)
	assigned, err := uc.Assigned(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{bound(t, "ws-a", false, "/home/u/a")}, assigned, "a refused list leaves the stored one as it was")

	require.NoError(t, uc.Replace(ctx, "b1", []models.WorkspaceAccess{access(t, "ws-b", true)}))
	assigned, err = uc.Assigned(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{bound(t, "ws-b", true, "/home/u/b")}, assigned)
}

// TestAssignedHidesAnAssignmentThatNoLongerGrants: the settings screen ticks only the assignments that still grant access, so a
// workspace whose folder was replaced is not shown as active.
func TestAssignedHidesAnAssignmentThatNoLongerGrants(t *testing.T) {
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {
		bound(t, "ws-a", false, "/home/u/a"),
		bound(t, "ws-r", true, "/home/u/r"),
	}}}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{
		{ID: "ws-a", Name: "A", Path: "/home/u/a"},
		{ID: "ws-r", Name: "R", Path: "/private/q"},
	}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	assigned, err := uc.Assigned(context.Background(), "b1")

	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{bound(t, "ws-a", false, "/home/u/a")}, assigned)
}

func TestChoicesListEveryWorkspaceAndFlagTheRefusedOnes(t *testing.T) {
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{
		{ID: "ws-a", Name: "A", Path: "/home/u/a"},
		{ID: "ws-data", Name: "Data", Path: "/home/u/.iworkflow"},
	}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: &fakeAccess{}, Catalog: catalog, Policy: testPolicy})

	choices, err := uc.Choices(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []application.WorkspaceChoice{
		{ID: "ws-a", Name: "A", Path: "/home/u/a", Refused: false},
		{ID: "ws-data", Name: "Data", Path: "/home/u/.iworkflow", Refused: true},
	}, choices)
}
