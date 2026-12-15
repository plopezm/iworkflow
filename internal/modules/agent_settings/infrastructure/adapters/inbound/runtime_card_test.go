package inbound_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/agent_settings/application"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound"
)

// scanner is a RuntimeRescanPort that counts the rescans.
type scanner struct{ calls int }

func (s *scanner) Rescan(context.Context) { s.calls++ }

func newCardRouter(t *testing.T, repository *fakeRepository, scan *scanner) http.Handler {
	t.Helper()
	catalogModels := &fakeModels{}
	profiles := &fakeProfiles{}
	handlers := inbound.NewHandlers(
		application.NewGetAgentSettings(repository),
		application.NewUpdateAgentSettings(repository, catalogModels, profiles),
		application.NewListModels(repository, catalogModels),
		application.NewListProfiles(profiles),
		application.NewListRuntimes(onlyInstalled{models.RuntimePi: true, models.RuntimeClaude: true}),
	).WithRuntimeRescan(application.NewRescanRuntimes(scan))
	router := chi.NewRouter()
	handlers.Mount(router)
	return web.Locale(router)
}

func serveCard(router http.Handler, method, target string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRuntimeCardListsTheInstalledAgentsAndOffersARescan(t *testing.T) {
	router := newCardRouter(t, &fakeRepository{}, &scanner{})

	rec := serveCard(router, http.MethodGet, "/agent-settings/runtime-card", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, `id="agent-runtime-card"`)
	require.Contains(t, body, `<option value="pi"`)
	require.Contains(t, body, `<option value="claude"`)
	require.Contains(t, body, `hx-post="/agent-settings/runtime-card"`)
	require.Contains(t, body, `hx-post="/agent-settings/runtime-card/rescan"`)
}

func TestRuntimeCardChoosingAnAgentStoresItAndKeepsTheListFilled(t *testing.T) {
	repository := &fakeRepository{}
	router := newCardRouter(t, repository, &scanner{})

	chosen := serveCard(router, http.MethodPost, "/agent-settings/runtime-card", url.Values{"value": {"claude"}})
	require.Equal(t, http.StatusOK, chosen.Code)
	require.Contains(t, chosen.Body.String(), `<option value="claude" selected`)

	cleared := serveCard(router, http.MethodPost, "/agent-settings/runtime-card", url.Values{"value": {""}})
	require.Equal(t, http.StatusOK, cleared.Code)
	require.Contains(t, cleared.Body.String(), `<option value="pi"`, "the empty choice must not empty the list")
	require.Contains(t, cleared.Body.String(), `<option value="claude"`)
}

func TestRuntimeCardRescanProbesAgainAndRendersTheCard(t *testing.T) {
	scan := &scanner{}
	router := newCardRouter(t, &fakeRepository{}, scan)

	rec := serveCard(router, http.MethodPost, "/agent-settings/runtime-card/rescan", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, scan.calls)
	require.Contains(t, rec.Body.String(), `id="agent-runtime-card"`)
	require.Contains(t, rec.Body.String(), `<option value="pi"`)
}
