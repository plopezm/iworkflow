package inbound_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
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

// shellPage renders the shell document the way a page visit does.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
func shellPage(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, web.Shell("Board"))
}

// A page visit renders the shell with the look saved in the database: the first paint has the stored values.
func TestTheSavedLookReachesTheFirstPaintOfAPageVisit(t *testing.T) {
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	saved, err := models.NewAppearance(models.AppearanceInput{Theme: "light", Palette: "forest", Panel: 50, Blur: 3, Window: 20, Bubbles: "classic", Glow: "off"})
	require.NoError(t, err)
	require.NoError(t, repository.SaveAppearance(t.Context(), saved))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	page := web.Locale(inbound.AppearanceSource(logger, application.NewGetAppearance(repository))(http.HandlerFunc(shellPage)))

	recorder := httptest.NewRecorder()
	page.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	html := recorder.Body.String()
	require.Contains(t, html, `data-theme-mode="light"`)
	require.Contains(t, html, `data-palette="forest"`)
	require.Contains(t, html, `data-bubbles="classic"`)
	require.Contains(t, html, `data-glow="off"`)
	require.Contains(t, html, "--glass-n:50")
	require.Contains(t, html, "--glass-blur-px:3px")
	require.Contains(t, html, "--window-tint:80")
	require.Contains(t, html, `"palette":"forest"`)
	require.NotContains(t, html, "localStorage")
}

// A page without a saved look renders the defaults, and a failed read falls back to them instead of failing the page.
func TestAPageVisitRendersTheDefaultsWhenTheSavedLookCannotBeRead(t *testing.T) {
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	page := web.Locale(inbound.AppearanceSource(logger, application.NewGetAppearance(failingReads{repository}))(http.HandlerFunc(shellPage)))

	recorder := httptest.NewRecorder()
	page.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	require.Equal(t, http.StatusOK, recorder.Code)
	html := recorder.Body.String()
	require.Contains(t, html, `data-theme-mode="system"`)
	require.Contains(t, html, fmt.Sprintf("--glass-n:%d", 100-models.PanelBounds().Default))
	require.Contains(t, html, fmt.Sprintf("--glass-blur-px:%dpx", models.BlurBounds().Default))
	require.Contains(t, html, fmt.Sprintf("--window-tint:%d", 100-models.WindowBounds().Default))
	require.Contains(t, html, `<html lang="en"`)
}

// A row this build cannot read shows the defaults and leaves a log entry that names the corruption.
func TestACorruptSavedLookRendersTheDefaultsAndLogsIt(t *testing.T) {
	db := dbtest.New(t)
	insertRawPreference(t, db, "appearance", `{"theme":"neon"}`)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	page := web.Locale(inbound.AppearanceSource(logger, application.NewGetAppearance(persistence.NewPreferencesRepository(db)))(http.HandlerFunc(shellPage)))

	recorder := httptest.NewRecorder()
	page.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	require.Contains(t, recorder.Body.String(), `data-theme-mode="system"`)
	require.Contains(t, logs.String(), "saved appearance is corrupt")
}

// insertRawPreference stores a value the way an older or foreign build could have left it.
func insertRawPreference(t *testing.T, db *sql.DB, key string, value string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), "INSERT INTO app_preferences (key, value) VALUES (?, ?)", key, value)
	require.NoError(t, err)
}

// failingReads answers every read with a storage error; writes still go through.
type failingReads struct {
	*persistence.PreferencesRepository
}

func (failingReads) Appearance(context.Context) (*models.Appearance, error) {
	return nil, errStorageDown
}
