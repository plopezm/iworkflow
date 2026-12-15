package inbound_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/preferences/application"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/outbound/persistence"
)

const validLookBody = `{"theme":"dark","palette":"ocean","panel":40,"blur":8,"window":10,"bubbles":"classic","glow":"off"}`

// appearanceHandlers mounts the appearance handlers on top of the given repository. Both the working setup and the
// failing setups use it, so they differ only in the repository they pass.
func appearanceHandlers(repository outbound.PreferencesRepository) http.Handler {
	handlers := inbound.NewHandlers(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, inbound.UseCases{
		SaveAppearance:  application.NewSaveAppearance(repository),
		ResetAppearance: application.NewResetAppearance(repository),
	})
	router := chi.NewRouter()
	handlers.Routes(router)
	return router
}

// appearanceRouter is the handlers on a migrated database, so the answers and the stored values are both checked.
type appearanceRouter struct {
	router     http.Handler
	repository *persistence.PreferencesRepository
}

func newAppearanceRouter(t *testing.T) appearanceRouter {
	t.Helper()
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	return appearanceRouter{router: appearanceHandlers(repository), repository: repository}
}

func (a appearanceRouter) post(t *testing.T, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	a.router.ServeHTTP(recorder, req)
	return recorder
}

func TestSaveAppearanceStoresTheWholeLookAndAnswersWithTheStoredValues(t *testing.T) {
	app := newAppearanceRouter(t)

	recorder := app.post(t, "/preferences/appearance",
		`{"theme":"dark","palette":"ocean","panel":500,"blur":8,"window":10,"bubbles":"classic","glow":"off","agentFont":"large"}`)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
	var answer dto.AppearanceBody
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &answer))
	require.Equal(t, dto.AppearanceBody{Theme: "dark", Palette: "ocean", Panel: models.PanelBounds().Max, Blur: 8, Window: 10, Bubbles: "classic", Glow: "off", AgentFont: "large"}, answer)

	stored, err := app.repository.Appearance(t.Context())
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Equal(t, answer, dto.FromAppearance(*stored))
}

func TestSaveAppearanceRejectsAThemeOutsideLightDarkSystemAndKeepsTheStoredLook(t *testing.T) {
	app := newAppearanceRouter(t)
	require.Equal(t, http.StatusOK, app.post(t, "/preferences/appearance", `{"theme":"light","palette":"rose","panel":30}`).Code)

	recorder := app.post(t, "/preferences/appearance", `{"theme":"neon","palette":"ocean","panel":10}`)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.Contains(t, recorder.Body.String(), "tema no válido")
	stored, err := app.repository.Appearance(t.Context())
	require.NoError(t, err)
	require.Equal(t, models.ThemeLight, stored.Theme())
	require.Equal(t, 30, stored.Panel())
}

func TestSaveAppearanceRejectsMalformedBodiesAndUnknownFields(t *testing.T) {
	app := newAppearanceRouter(t)

	for _, body := range []string{`not json`, `{"theme":"dark","unexpected":true}`, `{"theme":"dark","panel":"lots"}`} {
		recorder := app.post(t, "/preferences/appearance", body)
		require.Equal(t, http.StatusBadRequest, recorder.Code, body)
	}
	stored, err := app.repository.Appearance(t.Context())
	require.NoError(t, err)
	require.Nil(t, stored, "a malformed request never reaches storage")
}

func TestSaveAppearanceRejectsDataAfterTheJSONValue(t *testing.T) {
	app := newAppearanceRouter(t)

	for _, body := range []string{validLookBody + `{"theme":"light"}`, validLookBody + ` garbage`} {
		recorder := app.post(t, "/preferences/appearance", body)
		require.Equal(t, http.StatusBadRequest, recorder.Code, body)
	}
	stored, err := app.repository.Appearance(t.Context())
	require.NoError(t, err)
	require.Nil(t, stored, "a request with trailing data never reaches storage")
}

func TestSaveAppearanceAnswersAnOversizedBodyWith413AndSavesNothing(t *testing.T) {
	app := newAppearanceRouter(t)
	padding := strings.Repeat(" ", dto.AppearanceBodyBytes)

	recorder := app.post(t, "/preferences/appearance", validLookBody+padding)

	require.Equal(t, http.StatusRequestEntityTooLarge, recorder.Code)
	stored, err := app.repository.Appearance(t.Context())
	require.NoError(t, err)
	require.Nil(t, stored)
}

// A storage failure answers 500 for a complete, valid body, and the read-back through the working repository shows
// that nothing was persisted.
func TestSaveAppearanceAnswersAStorageFailureWithoutSavingAnything(t *testing.T) {
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	router := appearanceHandlers(closedRepository{repository})
	req := httptest.NewRequest(http.MethodPost, "/preferences/appearance", strings.NewReader(validLookBody))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusInternalServerError, recorder.Code)
	require.Equal(t, "could not save the appearance\n", recorder.Body.String())
	stored, err := repository.Appearance(t.Context())
	require.NoError(t, err)
	require.Nil(t, stored, "the working repository still has no saved look")
}

func TestResetAppearanceRestoresTheDefaultsOnTheServer(t *testing.T) {
	app := newAppearanceRouter(t)
	require.Equal(t, http.StatusOK, app.post(t, "/preferences/appearance", `{"theme":"dark","palette":"rose","panel":60,"blur":2,"window":70,"bubbles":"classic","glow":"off"}`).Code)

	recorder := app.post(t, "/preferences/appearance/reset", "")

	require.Equal(t, http.StatusOK, recorder.Code)
	var answer dto.AppearanceBody
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &answer))
	require.Equal(t, dto.FromAppearance(models.DefaultAppearance()), answer)
	stored, err := app.repository.Appearance(t.Context())
	require.NoError(t, err)
	require.Equal(t, models.DefaultAppearance(), *stored)
}

func TestTheEncodedBodyRoundTripsThroughTheDecoder(t *testing.T) {
	body, err := json.Marshal(dto.FromAppearance(models.DefaultAppearance()))
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/preferences/appearance", bytes.NewReader(body))

	input, err := dto.DecodeAppearance(httptest.NewRecorder(), req)

	require.NoError(t, err)
	look, err := models.NewAppearance(input)
	require.NoError(t, err)
	require.Equal(t, models.DefaultAppearance(), look)
}

var errStorageDown = errors.New("database is closed")

// closedRepository fails every write, the way a closed or unavailable database does. Reads still go through.
type closedRepository struct {
	*persistence.PreferencesRepository
}

func (closedRepository) SaveAppearance(context.Context, models.Appearance) error {
	return errStorageDown
}
