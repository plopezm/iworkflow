package bots_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
	mcpclient "iworkflow/internal/modules/bots/infrastructure/adapters/outbound/mcp"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
	prefsinbound "iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
)

// screenIDs hands out readable identifiers, so a test can name the bot or the memory it creates.
type screenIDs struct{ n atomic.Int64 }

func (s *screenIDs) NewID() string { return fmt.Sprintf("id%d", s.n.Add(1)) }

// screenClock is a clock that stands still, so the stamps of the screens are predictable.
type screenClock struct{ at time.Time }

func (c screenClock) Now() time.Time { return c.at }

// allowAllPaths judges every script command as inside the bot's directory: the paths are not what these tests check.
type allowAllPaths struct{}

func (allowAllPaths) Check(string, []string) error { return nil }

// openBotFolders accepts every bot directory: the screens test the forms, and the data folder rule is tested where it is wired.
type openBotFolders struct{}

func (openBotFolders) Check(context.Context, string) error { return nil }

// failingEmbedders stands for an embeddings endpoint that is down.
type failingEmbedders struct{}

func (failingEmbedders) For(context.Context, models.ModelRef) (outbound.Embedder, error) {
	return nil, errors.New("embeddings endpoint down")
}

// screenEnv is the bots screens over a migrated database, with the real use cases and the per-bot memory files in a
// temporary folder.
type screenEnv struct {
	repo     *persistence.Repository
	stores   *persistence.MemoryStores
	dir      string
	memory   application.MemoryDeps
	skills   application.SkillDeps
	handlers *inbound.Handlers
	router   chi.Router
	// guard is the guard of the bots, over the same database; it raises the requests the screens decide.
	guard     *guard.Guard
	permStore *persistence.PermissionStore
	audit     *persistence.GuardAudit
	web       *persistence.WebSettings
	// db is the database under the screens, for the tests that break one table to see the screen report it.
	db *sql.DB
	// mcp are the deps of the MCP server use cases, over the same database and the real client.
	mcp application.MCPServerDeps
	// catalog lists the workspaces of the editor; a test sets fail to make the list unreadable.
	catalog *switchCatalog
	// search is the managed search instance the web tab shows; a test sets its status. It starts disabled, as with IWF_SEARXNG=off.
	search *switchSearch
	// consent is the stored answer to the first-run question about the managed search.
	consent *persistence.SearchConsent
	// listing answers the models each provider offers; a test sets its ids or err.
	listing *switchListing
}

// switchCatalog lists no workspace, or fails with fail when it is set.
type switchCatalog struct{ fail error }

// switchSearch is the managed search instance of the screens: it reports the status a test sets.
type switchSearch struct{ status outbound.LocalSearchStatus }

// Status implements outbound.LocalSearchState.
func (s *switchSearch) Status() outbound.LocalSearchStatus { return s.status }

// ListWorkspaces implements outbound.WorkspaceCatalog.
func (c *switchCatalog) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	if c.fail != nil {
		return nil, c.fail
	}
	return nil, nil
}

// screenResolver answers the names of the exception tests: fileserver.lan is a private host, and any other name does not
// resolve. Nothing here reaches the real network.
func screenResolver(_ context.Context, host string) ([]netip.Addr, error) {
	if host == "fileserver.lan" {
		return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
	}
	return nil, fmt.Errorf("no such host %q", host)
}

// screenLocalAddrs is the machine's own address in the exception tests.
func screenLocalAddrs() ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("192.168.7.7")}, nil
}

// newScreenEnv builds the screens. A nil embedders leaves the bots without vectors.
func newScreenEnv(t *testing.T, embedders outbound.Embedders) screenEnv {
	t.Helper()
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	dir := t.TempDir()
	stores, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	ids := &screenIDs{}
	memory := application.MemoryDeps{
		Bots: repo, Stores: stores, Embedders: embedders, Clock: screenClock{at: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}, IDs: ids,
	}
	skills := application.SkillDeps{Memory: memory, Paths: allowAllPaths{}}
	clock := screenClock{at: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}
	permStore, err := persistence.NewPermissionStore(db, clock, ids)
	require.NoError(t, err)
	audit := persistence.NewGuardAudit(db)
	botGuard, err := guard.NewGuard(guard.Config{Roots: tools.NewBotRoots(repo, unusedDataFolder), Store: permStore, Auditor: audit, Clock: clock})
	require.NoError(t, err)
	permissions, err := persistence.NewPermissionBook(permStore, botGuard)
	require.NoError(t, err)
	web := persistence.NewWebSettings(db)
	vetter := tools.NewExceptionVetter(netguard.WithLookup(screenResolver), netguard.WithLocalAddrs(screenLocalAddrs))
	mcpDeps := application.MCPServerDeps{
		Servers: persistence.NewMCPServers(db), Client: mcpclient.NewClient(),
		Locate: func(context.Context, string, string) (outbound.MCPRun, error) {
			return outbound.MCPRun{Folder: t.TempDir()}, nil
		},
		IDs: &screenRevisions{},
	}
	catalog := &switchCatalog{}
	listing := &switchListing{}
	search := &switchSearch{status: outbound.LocalSearchStatus{Phase: outbound.LocalSearchDisabled}}
	consent := persistence.NewSearchConsent(db)
	handlers := inbound.NewHandlers(withSubscriptionLogins(inbound.UseCases{
		LocalSearch:          search,
		SetLocalSearch:       application.NewSetLocalSearch(consent, nil),
		GetSearchConsent:     application.NewGetLocalSearchConsent(consent),
		ChooseSearchConsent:  application.NewChooseLocalSearch(consent),
		ListPermissions:      application.NewListPermissions(permissions, repo),
		DecidePermission:     application.NewDecidePermission(permissions),
		RevokePermission:     application.NewRevokePermission(permissions),
		GetWebSearch:         application.NewGetWebSearch(web),
		SaveWebSearch:        application.NewSaveWebSearch(web),
		DeleteWebSearch:      application.NewDeleteWebSearch(web),
		ListFetchExceptions:  application.NewListFetchExceptions(web),
		AddFetchException:    application.NewAddFetchException(web, repo, vetter),
		DeleteFetchException: application.NewDeleteFetchException(web, repo),
		ListBots:             application.NewListBots(repo),
		GetBot:               application.NewGetBot(repo),
		CreateBot:            application.NewCreateBot(repo, repo, ids, openBotFolders{}),
		UpdateBot:            application.NewUpdateBot(repo, repo, openBotFolders{}),
		DeleteBot:            application.NewDeleteBot(repo, stores, nil, nil),
		ListProviders:        application.NewListProviders(repo),
		ListProviderModels:   application.NewListProviderModels(repo, listing),
		CachedProviderModels: application.NewCachedProviderModels(repo, noListingAtHand{}),
		CreateProvider:       application.NewCreateProvider(repo, ids),
		UpdateProvider:       application.NewUpdateProvider(repo, repo),
		DeleteProvider:       application.NewDeleteProvider(repo),
		SaveMemory:           application.NewSaveMemory(memory),
		ListChanges:          application.NewListChanges(memory),
		UpdateMemory:         application.NewUpdateMemory(memory),
		DeleteMemory:         application.NewDeleteMemory(memory),
		ListMemories:         application.NewListMemories(memory),
		ListSkills:           application.NewListSkills(skills),
		GetSkill:             application.NewGetSkill(skills),
		CreateSkill:          application.NewCreateSkill(skills),
		UpdateSkill:          application.NewUpdateSkill(skills),
		DeleteSkill:          application.NewDeleteSkill(skills),
		ListMCPServers:       application.NewListMCPServers(mcpDeps),
		AddMCPServer:         application.NewAddMCPServer(mcpDeps),
		EditMCPServer:        application.NewEditMCPServer(mcpDeps),
		RemoveMCPServer:      application.NewRemoveMCPServer(mcpDeps),
		TestMCPServer:        application.NewTestMCPServer(mcpDeps),
		MarkMCPTools:         application.NewMarkMCPTools(mcpDeps),
		Workspaces:           application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Access: persistence.NewWorkspaceAccess(db), Catalog: catalog, Policy: models.WorkspacePolicy{DataDir: t.TempDir(), Home: t.TempDir()}}),
	}, repo))
	r := chi.NewRouter()
	// The same guard the app puts in front of every route: a cross-site write never reaches the handlers.
	r.Use(prefsinbound.RejectCrossSiteWrites)
	handlers.Mount(r)
	return screenEnv{
		repo: repo, stores: stores, dir: dir, memory: memory, skills: skills, handlers: handlers, router: r,
		guard: botGuard, permStore: permStore, audit: audit, web: web, db: db, mcp: mcpDeps, catalog: catalog, search: search,
		consent: consent, listing: listing,
	}
}

// do sends a form to the router. The Host is the test server's, so a request without an Origin is same-site.
func (e screenEnv) do(t *testing.T, method string, path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

// render renders a component the way the dock and the handlers do.
func (e screenEnv) render(t *testing.T, component templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, component.Render(context.Background(), &buf))
	return buf.String()
}

// addProvider stores an OpenAI-compatible provider with no key, which serves chat and embeddings.
func (e screenEnv) addProvider(t *testing.T, id string, name string) {
	t.Helper()
	provider, err := models.NewProvider(id, name, models.KindOpenAI, models.CredentialAPIKey, "http://127.0.0.1:11434/v1", "")
	require.NoError(t, err)
	require.NoError(t, e.repo.SaveProvider(context.Background(), provider))
}

// addBot stores a bot on provider p1 with the given name, working directory and paused state.
func (e screenEnv) addBot(t *testing.T, id string, name string, workdir string, paused bool) {
	t.Helper()
	bot, err := models.NewBot(id, models.BotSpec{
		Name: name, SystemPrompt: "Be brief.", Chat: models.ModelRef{ProviderID: "p1", Model: "llama3"},
		Workdir: workdir, Toolsets: []models.Toolset{models.ToolMemory}, Paused: paused,
	})
	require.NoError(t, err)
	require.NoError(t, e.repo.SaveBot(context.Background(), bot))
}

// screenPermissionBook is the permission book of a fixture over db, wired as the app wires it, so a screen whose section row
// counts the open requests reads a real book.
func screenPermissionBook(t *testing.T, db *sql.DB, repo *persistence.Repository) *persistence.PermissionBook {
	t.Helper()
	clock := screenClock{at: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}
	store, err := persistence.NewPermissionStore(db, clock, &screenIDs{})
	require.NoError(t, err)
	botGuard, err := guard.NewGuard(guard.Config{Roots: tools.NewBotRoots(repo, unusedDataFolder), Store: store, Auditor: persistence.NewGuardAudit(db), Clock: clock})
	require.NoError(t, err)
	book, err := persistence.NewPermissionBook(store, botGuard)
	require.NoError(t, err)
	return book
}

// noListingAtHand is a cache that holds no listing, so the form asks for its lists.
type noListingAtHand struct{}

func (noListingAtHand) Cached(models.Provider) ([]string, bool) { return nil, false }
