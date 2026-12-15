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
	require.Equal(t, models.PanelBounds().Default, look.Panel())
	require.Equal(t, models.BlurBounds().Default, look.Blur())
	require.Equal(t, models.WindowBounds().Default, look.Window())
	require.Equal(t, models.BubblesRounded, look.Bubbles())
	require.Equal(t, models.GlowOn, look.Glow())
	require.Equal(t, models.FontNormal, look.AgentFont())
}

func TestBoundsAccessorsReturnTheSameRangeEveryTime(t *testing.T) {
	require.Equal(t, models.PanelBounds(), models.PanelBounds())
	require.Equal(t, models.BlurBounds(), models.BlurBounds())
	require.Equal(t, models.WindowBounds(), models.WindowBounds())
	require.Less(t, models.PanelBounds().Min, models.PanelBounds().Max)
}

func TestNewAppearanceClampsEverySliderIntoItsRange(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Panel: models.PanelBounds().Max + 420, Blur: models.BlurBounds().Min - 3, Window: models.WindowBounds().Max + 1})

	require.NoError(t, err)
	require.Equal(t, models.PanelBounds().Max, look.Panel())
	require.Equal(t, models.BlurBounds().Min, look.Blur())
	require.Equal(t, models.WindowBounds().Max, look.Window())
}

func TestNewAppearanceKeepsValuesInsideTheRanges(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{
		Theme: "light", Panel: models.PanelBounds().Min, Blur: models.BlurBounds().Max, Window: models.WindowBounds().Default,
	})

	require.NoError(t, err)
	require.Equal(t, models.PanelBounds().Min, look.Panel())
	require.Equal(t, models.BlurBounds().Max, look.Blur())
	require.Equal(t, models.WindowBounds().Default, look.Window())
}

func TestNewAppearanceFallsBackToDefaultsForUnknownChoices(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "system", Palette: "neon", Bubbles: "square", Glow: "maybe", AgentFont: "huge"})

	require.NoError(t, err)
	require.Equal(t, models.PaletteDefault, look.Palette())
	require.Equal(t, models.BubblesRounded, look.Bubbles())
	require.Equal(t, models.GlowOn, look.Glow())
	require.Equal(t, models.FontNormal, look.AgentFont())
}

func TestNewAppearanceAcceptsEveryKnownChoice(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Palette: "rose", Bubbles: "classic", Glow: "off", AgentFont: "xlarge"})

	require.NoError(t, err)
	require.Equal(t, models.FontXLarge, look.AgentFont())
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

func TestParseThemeModeIsStrictAndReturnsTheZeroValueOnError(t *testing.T) {
	mode, err := models.ParseThemeMode(" dark ")
	require.NoError(t, err)
	require.Equal(t, models.ThemeDark, mode)

	mode, err = models.ParseThemeMode("neon")
	var invalid *domainerrors.InvalidThemeError
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, models.ThemeMode(""), mode, "a rejected theme carries no meaningful value")
}

func TestLenientParsersFallBackToTheirDefaults(t *testing.T) {
	require.Equal(t, models.PaletteOcean, models.PaletteOrDefault(" ocean "))
	require.Equal(t, models.PaletteDefault, models.PaletteOrDefault("neon"))
	require.Equal(t, models.BubblesClassic, models.BubbleStyleOrDefault("classic"))
	require.Equal(t, models.BubblesRounded, models.BubbleStyleOrDefault("square"))
	require.Equal(t, models.GlowOff, models.GlowOrDefault("off"))
	require.Equal(t, models.GlowOn, models.GlowOrDefault("maybe"))
}

func TestPaletteListStartsWithTheDefaultAndKeepsItsOrder(t *testing.T) {
	require.Equal(t, []models.Palette{
		models.PaletteDefault, models.PaletteOcean, models.PaletteForest, models.PaletteSunset, models.PaletteRose,
	}, models.AppearancePalettes())
}

func TestInputRebuildsTheSameLook(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Palette: "sunset", Panel: 35, Blur: 6, Window: 80, Bubbles: "classic", Glow: "off"})
	require.NoError(t, err)

	again, err := models.NewAppearance(look.Input())

	require.NoError(t, err)
	require.Equal(t, look, again)
}

func TestInputCarriesEveryFieldOfTheLook(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Palette: "sunset", Panel: 35, Blur: 6, Window: 80, Bubbles: "classic", Glow: "off", AgentFont: "large"})
	require.NoError(t, err)

	input := look.Input()

	require.Equal(t, models.AppearanceInput{Theme: "dark", Palette: "sunset", Panel: 35, Blur: 6, Window: 80, Bubbles: "classic", Glow: "off", AgentFont: "large"}, input)
}

func TestAgentFontDefaultsToNormalForLooksSavedBeforeTheSetting(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark"})

	require.NoError(t, err)
	require.Equal(t, models.FontNormal, look.AgentFont())
	require.Equal(t, models.FontNormal, models.DefaultAppearance().AgentFont())
}
