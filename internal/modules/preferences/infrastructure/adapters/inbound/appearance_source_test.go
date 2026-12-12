package inbound_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/application"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/outbound/persistence"
)

// A page visit renders the shell with the look saved in the database: the first paint has the stored values.
func TestTheSavedLookReachesTheFirstPaintOfAPageVisit(t *testing.T) {
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	saved, err := models.NewAppearance(models.AppearanceInput{Theme: "light", Palette: "forest", Panel: 50, Blur: 3, Window: 20, Bubbles: "classic", Glow: "off"})
	require.NoError(t, err)
	require.NoError(t, repository.SaveAppearance(t.Context(), saved))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	page := web.Locale(inbound.AppearanceSource(logger, application.NewGetAppearance(repository))(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			web.Render(w, r, http.StatusOK, web.Shell("Board")) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
		},
	)))

	recorder := httptest.NewRecorder()
	page.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	html := recorder.Body.String()
	require.Contains(t, html, `data-theme-mode="light"`)
	require.Contains(t, html, `data-palette="forest"`)
	require.Contains(t, html, `data-bubbles="classic"`)
	require.Contains(t, html, `data-glow="off"`)
	require.Contains(t, html, `--glass-n:50;--glass-blur-px:3px;--window-tint:80`)
	require.Contains(t, html, `"palette":"forest"`)
	require.NotContains(t, html, "localStorage")
}

// A page without a saved look renders the defaults, and a failed read falls back to them instead of failing the page.
func TestAPageVisitRendersTheDefaultsWhenTheSavedLookCannotBeRead(t *testing.T) {
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	page := web.Locale(inbound.AppearanceSource(logger, application.NewGetAppearance(failingReads{repository}))(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			web.Render(w, r, http.StatusOK, web.Shell("Board")) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
		},
	)))

	recorder := httptest.NewRecorder()
	page.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	require.Equal(t, http.StatusOK, recorder.Code)
	html := recorder.Body.String()
	require.Contains(t, html, `data-theme-mode="system"`)
	require.Contains(t, html, `--glass-n:72;--glass-blur-px:14px;--window-tint:58`)
	require.Contains(t, html, `<html lang="en"`)
}

// failingReads answers every read with a storage error; writes still go through.
type failingReads struct {
	*persistence.PreferencesRepository
}

func (failingReads) Appearance(context.Context) (*models.Appearance, error) {
	return nil, errStorageDown
}
