package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/preferences/application"
	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
)

func TestGetAppearanceReturnsTheDefaultsBeforeAnySave(t *testing.T) {
	look, err := application.NewGetAppearance(newFakeRepository()).Execute(context.Background())

	require.NoError(t, err)
	require.Equal(t, models.DefaultAppearance(), look)
}

func TestGetAppearanceReturnsTheSavedLook(t *testing.T) {
	repository := newFakeRepository()
	saved, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Palette: "ocean", Panel: 40})
	require.NoError(t, err)
	repository.appearance = &saved

	look, err := application.NewGetAppearance(repository).Execute(context.Background())

	require.NoError(t, err)
	require.Equal(t, models.ThemeDark, look.Theme())
	require.Equal(t, 40, look.Panel())
}

func TestGetAppearanceReportsStorageFailures(t *testing.T) {
	repository := newFakeRepository()
	repository.readErr = errStorage

	look, err := application.NewGetAppearance(repository).Execute(context.Background())

	require.ErrorIs(t, err, errStorage)
	require.Equal(t, models.DefaultAppearance(), look)
}

func TestSaveAppearanceStoresTheValidatedLook(t *testing.T) {
	repository := newFakeRepository()

	look, err := application.NewSaveAppearance(repository).Execute(context.Background(), models.AppearanceInput{
		Theme: "light", Palette: "forest", Panel: 999, Blur: 5, Window: 10, Bubbles: "classic", Glow: "off",
	})

	require.NoError(t, err)
	require.Equal(t, 80, look.Panel())
	require.Equal(t, 1, repository.writes)
	require.NotNil(t, repository.appearance)
	require.Equal(t, look, *repository.appearance)
}

func TestSaveAppearanceRejectsAnInvalidThemeWithoutTouchingStorage(t *testing.T) {
	repository := newFakeRepository()

	_, err := application.NewSaveAppearance(repository).Execute(context.Background(), models.AppearanceInput{Theme: "neon"})

	var invalid *domainerrors.InvalidThemeError
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, 0, repository.writes)
	require.Nil(t, repository.appearance)
}

func TestSaveAppearanceReportsStorageFailures(t *testing.T) {
	repository := newFakeRepository()
	repository.writeErr = errStorage

	_, err := application.NewSaveAppearance(repository).Execute(context.Background(), models.AppearanceInput{Theme: "dark"})

	require.ErrorIs(t, err, errStorage)
}

func TestResetAppearanceStoresTheDefaults(t *testing.T) {
	repository := newFakeRepository()
	custom, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Panel: 60})
	require.NoError(t, err)
	repository.appearance = &custom

	look, err := application.NewResetAppearance(repository).Execute(context.Background())

	require.NoError(t, err)
	require.Equal(t, models.DefaultAppearance(), look)
	require.Equal(t, models.DefaultAppearance(), *repository.appearance)
}
