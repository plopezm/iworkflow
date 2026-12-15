package inbound_test

import (
	"context"
	"errors"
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

// cardHandlers builds the handlers over repository, with two installed agents and no rescan wired.
func cardHandlers(repository *fakeRepository) *inbound.Handlers {
	return inbound.NewHandlers(
		application.NewGetAgentSettings(repository),
		application.NewUpdateAgentSettings(repository, &fakeModels{}, &fakeProfiles{}),
		application.NewListModels(repository, &fakeModels{}),
		application.NewListProfiles(&fakeProfiles{}),
		application.NewListRuntimes(onlyInstalled{models.RuntimePi: true, models.RuntimeClaude: true}),
	)
}

// mountCard mounts handlers the way the app does: behind the locale middleware.
func mountCard(handlers *inbound.Handlers) http.Handler {
	router := chi.NewRouter()
	handlers.Mount(router)
	return web.Locale(router)
}

func newCardRouter(t *testing.T, repository *fakeRepository, scan *scanner) http.Handler {
	t.Helper()
	return mountCard(cardHandlers(repository).WithRuntimeRescan(application.NewRescanRuntimes(scan)))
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

func TestRuntimeCardShowsOnlyTheErrorWhenTheSettingsCannotBeRead(t *testing.T) {
	router := mountCard(cardHandlers(&fakeRepository{getErr: errors.New("settings store offline")}))

	rec := serveCard(router, http.MethodGet, "/agent-settings/runtime-card", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "settings store offline")
	require.NotContains(t, rec.Body.String(), "<select", "no selector without the stored settings")
	require.NotContains(t, rec.Body.String(), `hx-post="/agent-settings/runtime-card/rescan"`)
}

func TestRuntimeCardFailedChangeShowsTheNoticeAndKeepsTheStoredAgent(t *testing.T) {
	repository := &fakeRepository{
		settings: models.AgentSettings{Runtime: runtimeRef(models.RuntimePi)},
		saveErr:  errors.New("disk full"),
	}
	router := mountCard(cardHandlers(repository))

	rec := serveCard(router, http.MethodPost, "/agent-settings/runtime-card", url.Values{"value": {"claude"}})

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, "disk full", "the notice names the failure")
	require.Contains(t, body, `<option value="pi" selected`, "the card keeps the stored agent")
	require.NotContains(t, body, `<option value="claude" selected`)
	require.Equal(t, runtimeRef(models.RuntimePi), repository.snapshot().Runtime, "nothing is stored")
}

func TestRuntimeCardRescanWithoutAWiredScanStillAnswersTheCard(t *testing.T) {
	router := mountCard(cardHandlers(&fakeRepository{}))

	rec := serveCard(router, http.MethodPost, "/agent-settings/runtime-card/rescan", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `id="agent-runtime-card"`)
	require.Contains(t, rec.Body.String(), `<option value="pi"`)
}

func TestRuntimeCardRejectsAMalformedFormBody(t *testing.T) {
	repository := &fakeRepository{settings: models.AgentSettings{Runtime: runtimeRef(models.RuntimePi)}}
	router := mountCard(cardHandlers(repository))
	req := httptest.NewRequest(http.MethodPost, "/agent-settings/runtime-card", strings.NewReader("value=%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "invalid form\n", rec.Body.String())
	require.Equal(t, runtimeRef(models.RuntimePi), repository.snapshot().Runtime, "a rejected form stores nothing")
}
