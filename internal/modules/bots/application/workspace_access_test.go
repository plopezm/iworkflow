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

func access(t *testing.T, id string, write bool) models.WorkspaceAccess {
	t.Helper()
	a, err := models.NewWorkspaceAccess(id, write)
	require.NoError(t, err)
	return a
}

// TestGrantedResolvesTheCurrentPathsAndSkipsWhatIsGone: the grants are the stored ids resolved now. A deleted workspace grants
// nothing; a workspace that was moved under the data folder is refused at this use.
func TestGrantedResolvesTheCurrentPathsAndSkipsWhatIsGone(t *testing.T) {
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{
		"b1": {access(t, "ws-b", true), access(t, "ws-a", false), access(t, "ws-deleted", true), access(t, "ws-moved", true)},
	}}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{
		{ID: "ws-a", Name: "A", Path: "/home/u/a"},
		{ID: "ws-b", Name: "B", Path: "/home/u/b"},
		{ID: "ws-moved", Name: "M", Path: "/home/u/.iworkflow/moved"},
	}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	granted, err := uc.Granted(context.Background(), "b1")

	require.NoError(t, err)
	assert.Equal(t, []models.GrantedWorkspace{
		{WorkspaceID: "ws-a", Name: "A", Path: "/home/u/a", Write: false},
		{WorkspaceID: "ws-b", Name: "B", Path: "/home/u/b", Write: true},
	}, granted)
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
		Access: &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {access(t, "ws-a", true)}}}, Policy: testPolicy,
	})
	granted, err = noCatalog.Granted(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, granted, "without a catalog no workspace can be seen")
}

func TestGrantedFailsWhenTheCatalogFails(t *testing.T) {
	catalogErr := errors.New("workspaces unreadable")
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{
		Access:  &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {access(t, "ws-a", false)}}},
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

// TestReplaceStoresTheCheckedAssignmentsAndKeepsTheStoreWhenRefused: a refused list changes nothing; an accepted one replaces
// the bot's assignments.
func TestReplaceStoresTheCheckedAssignmentsAndKeepsTheStoreWhenRefused(t *testing.T) {
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b1": {access(t, "ws-a", false)}}}
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-a", Name: "A", Path: "/home/u/a"}, {ID: "ws-b", Name: "B", Path: "/home/u/b"}}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})
	ctx := context.Background()

	err := uc.Replace(ctx, "b1", []models.WorkspaceAccess{access(t, "ws-b", true), access(t, "ws-gone", false)})
	require.ErrorIs(t, err, berrors.ErrWorkspaceNotFound)
	assigned, err := uc.Assigned(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{access(t, "ws-a", false)}, assigned, "a refused list leaves the stored one as it was")

	require.NoError(t, uc.Replace(ctx, "b1", []models.WorkspaceAccess{access(t, "ws-b", true)}))
	assigned, err = uc.Assigned(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{access(t, "ws-b", true)}, assigned)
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
