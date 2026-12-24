package tasks_test

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/infrastructure/di"
)

// nodeCatalogOf is the node catalog of the tests: the enabled nodes it lists.
type nodeCatalogOf []outbound.NodeOption

// Enabled lists the nodes.
func (c nodeCatalogOf) Enabled(context.Context) ([]outbound.NodeOption, error) {
	return c, nil
}

// Get reports the node when it is listed.
func (c nodeCatalogOf) Get(_ context.Context, id string) (outbound.NodeOption, bool, error) {
	for _, node := range c {
		if node.ID == id {
			return node, true, nil
		}
	}
	return outbound.NodeOption{}, false, nil
}

// boardRouterWithNodes is boardRouter with the irelay nodes of the run-on selector given.
func boardRouterWithNodes(t *testing.T, repo *Repo, nodes outbound.NodeCatalog) chi.Router {
	t.Helper()
	module := boardModuleWithNodes(t, repo, nodes)
	router := chi.NewRouter()
	module.Routes(router)
	return router
}

// boardModuleWithNodes is the tasks module with the irelay nodes of the run-on selector given.
func boardModuleWithNodes(t *testing.T, repo *Repo, nodes outbound.NodeCatalog) *di.Module {
	t.Helper()
	module, err := di.NewModule(di.Deps{
		DB:             repo.DB,
		Workspaces:     listingLookup{workspaceLookup{repo: repo}},
		AttachmentsDir: t.TempDir(),
		WorktreesDir:   t.TempDir(),
		Binaries:       testBinaries,
		LaunchSettings: stubSettings{},
		DiffExplainer:  stubExplainer{},
		NodeCatalog:    nodes,
	})
	require.NoError(t, err)
	t.Cleanup(module.ShutdownEvents)
	return module
}

// storedNodeColumn reads the node column of the only task straight from the database: NULL is this PC.
func storedNodeColumn(t *testing.T, repo *Repo) sql.NullString {
	t.Helper()
	var node sql.NullString
	require.NoError(t, repo.DB.QueryRowContext(context.Background(), "SELECT node_id FROM tasks").Scan(&node))
	return node
}

// A task created for an enabled node is stored with it.
func TestCreateTaskOnAnEnabledNodeStoresTheNode(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, t.TempDir())
	router := boardRouterWithNodes(t, repo, nodeCatalogOf{{ID: "node-ana", Name: "Ana"}})
	fields := createFields(workspaceID)
	fields["node_id"] = []string{"node-ana"}

	recorder, _ := doMultipart(t, router, "/board/tasks", fields, nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "board:refresh", recorder.Header().Get("HX-Trigger"))
	require.Equal(t, 1, taskCount(t, repo))
	assert.Equal(t, sql.NullString{String: "node-ana", Valid: true}, storedNodeColumn(t, repo))
}

// A node that is unknown or disabled refuses the form with the translated error: nothing is stored.
func TestCreateTaskOnAnUnavailableNodeStoresNothingAndShowsTheError(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, t.TempDir())
	router := boardRouterWithNodes(t, repo, nodeCatalogOf{{ID: "node-ana", Name: "Ana"}})
	fields := createFields(workspaceID)
	fields["node_id"] = []string{"node-zz"}

	recorder, body := doMultipart(t, router, "/board/tasks", fields, nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, recorder.Header().Get("HX-Trigger"), "a refused form does not refresh the board")
	assert.Contains(t, body, dto.NodeUnavailable().Text(context.Background()))
	assert.Equal(t, 0, taskCount(t, repo), "nothing is stored from a refused node")
}

// A create without a node is this PC: the column stays NULL, as every task before the column existed.
func TestCreateTaskWithoutANodeStaysOnThisPC(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, t.TempDir())
	router := boardRouterWithNodes(t, repo, nodeCatalogOf{{ID: "node-ana", Name: "Ana"}})

	recorder, _ := doMultipart(t, router, "/board/tasks", createFields(workspaceID), nil)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, taskCount(t, repo))
	assert.False(t, storedNodeColumn(t, repo).Valid)
}

// A backlog task whose node is no longer enabled still shows the selector, marked unavailable, with this PC as a way out.
func TestEditPageOfATaskOnARemovedNodeOffersThisPCAsAWayOut(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, t.TempDir())
	fields := createFields(workspaceID)
	fields["node_id"] = []string{"node-ana"}
	recorder, _ := doMultipart(t, boardRouterWithNodes(t, repo, nodeCatalogOf{{ID: "node-ana", Name: "Ana"}}), "/board/tasks", fields, nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	var id string
	require.NoError(t, repo.DB.QueryRowContext(context.Background(), "SELECT id FROM tasks").Scan(&id))

	// The node was removed: the catalog lists nothing. The edit page is a dock tab, rendered through its route.
	module := boardModuleWithNodes(t, repo, nodeCatalogOf{})
	var body strings.Builder
	for _, route := range module.Tabs() {
		if route.Name == "task_edit" {
			require.NoError(t, route.Render(context.Background(), dock.Params{"id": id}).Render(context.Background(), &body))
		}
	}
	require.NotEmpty(t, body.String())
	page := body.String()
	assert.Contains(t, page, `name="node_id"`)
	assert.Contains(t, page, "node-ana")
	assert.Contains(t, page, "node-ana (not available)")
	assert.Contains(t, page, `<select class="input" name="node_id"`)
}
