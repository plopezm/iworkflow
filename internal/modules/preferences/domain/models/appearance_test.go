package models_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
)

func TestDefaultAppearanceIsTheFreshInstallLook(t *testing.T) {
	look := models.DefaultAppearance()

	require.Equal(t, models.ThemeSystem, look.Theme())
	require.Equal(t, models.PaletteDefault, look.Palette())
	require.Equal(t, 28, look.Panel())
	require.Equal(t, 14, look.Blur())
	require.Equal(t, 42, look.Window())
	require.Equal(t, models.BubblesRounded, look.Bubbles())
	require.Equal(t, models.GlowOn, look.Glow())
}

func TestNewAppearanceClampsEverySliderIntoItsRange(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Panel: 500, Blur: -3, Window: 91})

	require.NoError(t, err)
	require.Equal(t, 80, look.Panel())
	require.Equal(t, 0, look.Blur())
	require.Equal(t, 90, look.Window())
}

func TestNewAppearanceKeepsValuesInsideTheRanges(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "light", Panel: 0, Blur: 30, Window: 45})

	require.NoError(t, err)
	require.Equal(t, 0, look.Panel())
	require.Equal(t, 30, look.Blur())
	require.Equal(t, 45, look.Window())
}

func TestNewAppearanceFallsBackToDefaultsForUnknownChoices(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "system", Palette: "neon", Bubbles: "square", Glow: "maybe"})

	require.NoError(t, err)
	require.Equal(t, models.PaletteDefault, look.Palette())
	require.Equal(t, models.BubblesRounded, look.Bubbles())
	require.Equal(t, models.GlowOn, look.Glow())
}

func TestNewAppearanceAcceptsEveryKnownChoice(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Palette: "rose", Bubbles: "classic", Glow: "off"})

	require.NoError(t, err)
	require.Equal(t, models.ThemeDark, look.Theme())
	require.Equal(t, models.PaletteRose, look.Palette())
	require.Equal(t, models.BubblesClassic, look.Bubbles())
	require.Equal(t, models.GlowOff, look.Glow())
}

func TestNewAppearanceRejectsAThemeOutsideLightDarkSystem(t *testing.T) {
	for _, theme := range []string{"", "Dark", "blue", " "} {
		_, err := models.NewAppearance(models.AppearanceInput{Theme: theme})

		var invalid *domainerrors.InvalidThemeError
		require.ErrorAs(t, err, &invalid, theme)
	}
}

func TestPaletteListStartsWithTheDefaultAndKeepsItsOrder(t *testing.T) {
	require.Equal(t, []models.Palette{
		models.PaletteDefault, models.PaletteOcean, models.PaletteForest, models.PaletteSunset, models.PaletteRose,
	}, models.AppearancePalettes())
}
