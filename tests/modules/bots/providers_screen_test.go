package bots_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/presentation/state"
	prefsinbound "iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
)

const typedSecret = "sk-TYPED-SECRET-9f3a"

// providerTestIDs hands out readable identifiers, so a test can name the provider it creates.
type providerTestIDs struct{ n atomic.Int64 }

func (s *providerTestIDs) NewID() string { return fmt.Sprintf("id%d", s.n.Add(1)) }

// providerFixture is the providers screen over a migrated database, with the real use cases.
type providerFixture struct {
	repo        *persistence.Repository
	permissions *persistence.PermissionBook
	router      chi.Router
}

func newProviderFixture(t *testing.T) providerFixture {
	t.Helper()
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	ids := &providerTestIDs{}
	permissions := screenPermissionBook(t, db, repo)
	handlers := inbound.NewHandlers(withSubscriptionLogins(inbound.UseCases{
		ListBots:        application.NewListBots(repo),
		ListPermissions: application.NewListPermissions(permissions, repo),
		ListProviders:   application.NewListProviders(repo),
		CreateProvider:  application.NewCreateProvider(repo, ids),
		UpdateProvider:  application.NewUpdateProvider(repo, repo),
		DeleteProvider:  application.NewDeleteProvider(repo),
	}, repo))
	r := chi.NewRouter()
	// The same guard the app puts in front of every route: a cross-site write never reaches the handlers.
	r.Use(prefsinbound.RejectCrossSiteWrites)
	handlers.Mount(r)
	return providerFixture{repo: repo, permissions: permissions, router: r}
}

// do sends a form to the router. The Host header is the test server's, so a request without an Origin is same-site.
func (f providerFixture) do(t *testing.T, method string, path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// renderPage renders the providers tab the way the dock does.
func renderPage(t *testing.T, f providerFixture) string {
	t.Helper()
	handlers := inbound.NewHandlers(withSubscriptionLogins(inbound.UseCases{
		ListBots: application.NewListBots(f.repo), ListProviders: application.NewListProviders(f.repo),
		ListPermissions: application.NewListPermissions(f.permissions, f.repo),
		CreateProvider:  application.NewCreateProvider(f.repo, &providerTestIDs{}), UpdateProvider: application.NewUpdateProvider(f.repo, f.repo),
		DeleteProvider: application.NewDeleteProvider(f.repo),
	}, f.repo))
	var buf bytes.Buffer
	require.NoError(t, handlers.ProvidersPage(context.Background()).Render(context.Background(), &buf))
	return buf.String()
}

func saveKey(t *testing.T, f providerFixture, id string, secret string) models.Provider {
	t.Helper()
	provider, err := models.NewProvider(id, "Local", models.KindOpenAI, models.CredentialAPIKey, "http://127.0.0.1:11434/v1", secret)
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveProvider(context.Background(), provider))
	return provider
}

func TestProvidersPageNeverShowsTheStoredSecret(t *testing.T) {
	f := newProviderFixture(t)
	saveKey(t, f, "p1", typedSecret)

	page := renderPage(t, f)
	assert.Contains(t, page, "Local", "the provider is listed")
	assert.Contains(t, page, "Key stored", "the screen says a key is stored")
	assert.NotContains(t, page, typedSecret, "the stored secret never reaches the page")

	rec := f.do(t, http.MethodGet, state.ProviderEditorURL("p1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `name="secret"`)
	assert.NotContains(t, rec.Body.String(), typedSecret, "the editor never shows the stored secret")
	assert.Contains(t, rec.Body.String(), `value=""`, "the secret field is empty, so a save keeps the stored one")
}

func TestSaveProviderCreatesIt(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Cloud"}, "kind": {"openai"}, "credential": {"api_key"}, "base_url": {"https://api.example.com/v1"}, "secret": {typedSecret},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider saved.")
	assert.NotContains(t, rec.Body.String(), typedSecret, "the answer never echoes the typed secret")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	require.Len(t, providers, 1)
	assert.Equal(t, typedSecret, providers[0].Secret(), "the key is stored")
}

func TestUpdateKeepsTheStoredSecretUnlessAskedToClearIt(t *testing.T) {
	f := newProviderFixture(t)
	saveKey(t, f, "p1", typedSecret)
	base := url.Values{"id": {"p1"}, "name": {"Renamed"}, "kind": {"openai"}, "credential": {"api_key"}, "base_url": {"http://127.0.0.1:11434/v1"}}

	rec := f.do(t, http.MethodPost, state.ProviderSavePath, base)
	require.Equal(t, http.StatusOK, rec.Code)
	stored, err := f.repo.GetProvider(context.Background(), "p1")
	require.NoError(t, err)
	assert.Equal(t, "Renamed", stored.Name())
	assert.Equal(t, typedSecret, stored.Secret(), "an empty secret field keeps the stored key")

	cleared := url.Values{}
	for k, v := range base {
		cleared[k] = v
	}
	cleared.Set("clear_secret", "1")
	rec = f.do(t, http.MethodPost, state.ProviderSavePath, cleared)
	require.Equal(t, http.StatusOK, rec.Code)
	stored, err = f.repo.GetProvider(context.Background(), "p1")
	require.NoError(t, err)
	assert.Empty(t, stored.Secret(), "clear_secret removes the stored key")
}

func TestRefusedSaveKeepsWhatWasTypedAndStoresNothing(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {""}, "kind": {"openai"}, "credential": {"api_key"}, "base_url": {"https://typed.example.com/v1"}, "secret": {typedSecret},
	})
	require.Equal(t, http.StatusOK, rec.Code, "a refused save is answered in the screen, not with an error status")
	body := rec.Body.String()
	assert.Contains(t, body, "the name is required", "the reason is shown")
	assert.Contains(t, body, "https://typed.example.com/v1", "what was typed is kept")
	assert.NotContains(t, body, typedSecret, "the refused secret is never echoed")

	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	assert.Empty(t, providers, "a refused save stores nothing")
}

func TestMalformedProviderFormIsBadRequest(t *testing.T) {
	f := newProviderFixture(t)
	req := httptest.NewRequest(http.MethodPost, state.ProviderSavePath, strings.NewReader("name=%zz"))
	req.Host = "localhost:8080"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestDeleteProviderInUseIsRefused(t *testing.T) {
	f := newProviderFixture(t)
	ctx := context.Background()
	saveKey(t, f, "p1", "")
	bot, err := models.NewBot("bot1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: t.TempDir(),
	})
	require.NoError(t, err)
	require.NoError(t, f.repo.SaveBot(ctx, bot))

	rec := f.do(t, http.MethodPost, state.ProviderDeletePath("p1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), berrors.ErrProviderInUse.Error(), "the refusal is shown")
	_, err = f.repo.GetProvider(ctx, "p1")
	require.NoError(t, err, "a provider in use is kept")
}

func TestDeleteUnusedProviderNotices(t *testing.T) {
	f := newProviderFixture(t)
	saveKey(t, f, "p1", "")
	rec := f.do(t, http.MethodPost, state.ProviderDeletePath("p1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Provider deleted.")
	_, err := f.repo.GetProvider(context.Background(), "p1")
	require.ErrorIs(t, err, berrors.ErrProviderNotFound)
}

func TestCrossSiteWriteNeverReachesTheProviderScreens(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodPost, state.ProviderSavePath, url.Values{
		"name": {"Evil"}, "kind": {"openai"}, "base_url": {"https://evil.example/v1"}, "secret": {typedSecret},
	}, "Origin", "https://evil.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	providers, err := f.repo.ListProviders(context.Background())
	require.NoError(t, err)
	assert.Empty(t, providers, "the cross-site write stores nothing")
}

func TestProviderEditorOfAnUnknownIDSaysSo(t *testing.T) {
	f := newProviderFixture(t)
	rec := f.do(t, http.MethodGet, state.ProviderEditorURL("nope"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "provider not found")
}
