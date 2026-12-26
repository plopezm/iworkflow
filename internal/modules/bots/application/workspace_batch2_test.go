package application_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// A workspace whose folder is gone is refused in the choices and grants nothing, even when it is still assigned.
func TestMissingWorkspaceFolderIsRefusedAndGrantsNothing(t *testing.T) {
	ctx := context.Background()
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-gone", Name: "Gone", Path: "/home/u/gone", Missing: true}}}
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b": {bound(t, "ws-gone", false, "/home/u/gone")}}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	choices, err := uc.Choices(ctx)
	require.NoError(t, err)
	assert.Equal(t, []application.WorkspaceChoice{{ID: "ws-gone", Name: "Gone", Path: "/home/u/gone", Refused: true}}, choices)

	granted, err := uc.Granted(ctx, "b")
	require.NoError(t, err)
	assert.Empty(t, granted, "a missing folder is not reachable")
}

// A workspace listed twice is kept once, writable when either entry asks for write (the documented duplicate rule).
func TestDuplicatedWorkspaceIsKeptOnceAndWritableWhenEitherEntryIs(t *testing.T) {
	ctx := context.Background()
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-a", Name: "A", Path: "/home/u/a"}}}
	store := &fakeAccess{}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	require.NoError(t, uc.Replace(ctx, "b", []models.WorkspaceAccess{access(t, "ws-a", false), access(t, "ws-a", true)}))
	assert.Equal(t, []models.WorkspaceAccess{bound(t, "ws-a", true, "/home/u/a")}, store.byBot["b"])
}

// An assignment that no longer grants is dropped from the grants, and the drop is logged with its workspace.
func TestDroppedAssignmentIsLoggedWithItsWorkspace(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	ctx := context.Background()
	catalog := &fakeCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-a", Name: "A", Path: "/home/u/a"}}}
	store := &fakeAccess{byBot: map[string][]models.WorkspaceAccess{"b": {bound(t, "ws-unregistered", false, "/home/u/gone")}}}
	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: store, Catalog: catalog, Policy: testPolicy})

	granted, err := uc.Granted(ctx, "b")
	require.NoError(t, err)
	assert.Empty(t, granted)
	assert.Contains(t, buf.String(), "ws-unregistered", "the dropped workspace is named in the log")
	assert.Contains(t, buf.String(), "level=WARN")
}
