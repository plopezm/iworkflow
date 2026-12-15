package state_test

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	corecomponents "iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/presentation/state"
)

// The defaults live once, in the domain model. These tests tie the other places that repeat them: the stylesheet
// fallbacks, the rendered sliders and the palette list the settings and the client share.

func TestStylesheetFallbacksMatchTheDomainDefaults(t *testing.T) {
	source, err := os.ReadFile("../../../../../web/tailwind.css")
	require.NoError(t, err)

	defaults := models.DefaultAppearance()
	require.Equal(t, 100-defaults.Panel(), cssNumber(t, source, `--glass-n:\s*(\d+);`), "--glass-n is 100 minus the panel transparency")
	require.Equal(t, defaults.Blur(), cssNumber(t, source, `--glass-blur-px:\s*(\d+)px;`))
	require.Equal(t, 100-defaults.Window(), cssNumber(t, source, `--window-tint:\s*(\d+);`), "--window-tint is 100 minus the window transparency")
}

func cssNumber(t *testing.T, source []byte, pattern string) int {
	t.Helper()
	match := regexp.MustCompile(pattern).FindSubmatch(source)
	require.NotNil(t, match, "the stylesheet must declare %s", pattern)
	value, err := strconv.Atoi(string(match[1]))
	require.NoError(t, err)
	return value
}

func TestSlidersRenderTheDomainBoundsAndDefaults(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	var out bytes.Buffer
	values := state.NewAppearanceValues(models.DefaultAppearance())

	require.NoError(t, corecomponents.AppearanceCard(values, state.AppearanceLimits()).Render(ctx, &out))

	html := out.String()
	panel := models.PanelBounds()
	blur := models.BlurBounds()
	window := models.WindowBounds()
	require.Regexp(t, regexp.MustCompile(`min="`+strconv.Itoa(panel.Min)+`" max="`+strconv.Itoa(panel.Max)+`"[^>]*value="`+strconv.Itoa(panel.Default)+`"[^>]*data-appearance-range="panel"`), html)
	require.Regexp(t, regexp.MustCompile(`min="`+strconv.Itoa(blur.Min)+`" max="`+strconv.Itoa(blur.Max)+`"[^>]*value="`+strconv.Itoa(blur.Default)+`"[^>]*data-appearance-range="blur"`), html)
	require.Regexp(t, regexp.MustCompile(`min="`+strconv.Itoa(window.Min)+`" max="`+strconv.Itoa(window.Max)+`"[^>]*value="`+strconv.Itoa(window.Default)+`"[^>]*data-appearance-range="window"`), html)
}

func TestTheSettingsPalettesAreTheDomainPalettes(t *testing.T) {
	var offered []models.Palette
	for _, option := range corecomponents.PaletteOptions() {
		offered = append(offered, models.Palette(option.Palette))
	}

	require.Equal(t, models.AppearancePalettes(), offered)
}

// Without a source installed the settings cards show the domain defaults: a zero look would render no chip selected
// and a 0 px blur. With a source installed they show the look of the request.
func TestTheSettingsCardsFallBackToTheDomainDefaultsWithoutASource(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})

	values := state.SavedAppearance(ctx)

	require.Equal(t, state.NewAppearanceValues(models.DefaultAppearance()), values)
	var out bytes.Buffer
	require.NoError(t, corecomponents.AppearanceCard(values, state.AppearanceLimits()).Render(ctx, &out))
	html := out.String()
	require.Regexp(t, regexp.MustCompile(`value="`+strconv.Itoa(models.PanelBounds().Default)+`"[^>]*data-appearance-range="panel"`), html)
	require.Regexp(t, regexp.MustCompile(`data-appearance-output="blur"[^>]*>`+strconv.Itoa(models.BlurBounds().Default)+` px<`), html)
	require.Regexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-appearance-choice="glow:on"`), html)
}

func TestTheSettingsCardsShowTheLookOfTheRequestWhenASourceIsInstalled(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "dark", Panel: 40})
	require.NoError(t, err)
	ctx := web.WithAppearance(context.Background(), func(context.Context) corecomponents.AppearanceState {
		return state.NewAppearanceState(look)
	})

	require.Equal(t, state.NewAppearanceValues(look), state.SavedAppearance(ctx))
}

// The client keeps its own list of palettes, to check a stored state. This ties that list to the domain.
func TestTheClientKnowsTheSamePalettesAsTheDomain(t *testing.T) {
	source, err := os.ReadFile("../../../../../web/static/js/appearance.js")
	require.NoError(t, err)
	list := regexp.MustCompile(`palette: \[([^\]]*)\]`).FindSubmatch(source)
	require.NotNil(t, list, "appearance.js must declare the palette choices")
	var fromClient []string
	for _, quoted := range regexp.MustCompile(`'([a-z]+)'`).FindAllSubmatch(list[1], -1) {
		fromClient = append(fromClient, string(quoted[1]))
	}
	var fromDomain []string
	for _, palette := range models.AppearancePalettes() {
		fromDomain = append(fromDomain, string(palette))
	}

	require.Equal(t, fromDomain, fromClient)
}

// The state block carries the ranges and the defaults the client checks a stored state against.
func TestTheAppearanceStateCarriesTheDomainRangesAndDefaults(t *testing.T) {
	carried := state.NewAppearanceState(models.DefaultAppearance())

	require.Equal(t, state.NewAppearanceValues(models.DefaultAppearance()), carried.Defaults)
	require.Equal(t, corecomponents.SliderLimits{Min: models.PanelBounds().Min, Max: models.PanelBounds().Max}, carried.Limits.Panel)
	require.Equal(t, corecomponents.SliderLimits{Min: models.BlurBounds().Min, Max: models.BlurBounds().Max}, carried.Limits.Blur)
	require.Equal(t, corecomponents.SliderLimits{Min: models.WindowBounds().Min, Max: models.WindowBounds().Max}, carried.Limits.Window)
}

func TestAStoredLookMapsOntoTheValuesTheCardsRender(t *testing.T) {
	look, err := models.NewAppearance(models.AppearanceInput{Theme: "light", Palette: "rose", Panel: 999, Blur: 2, Window: 7, Bubbles: "classic", Glow: "off", AgentFont: "small"})
	require.NoError(t, err)

	values := state.NewAppearanceValues(look)

	require.Equal(t, corecomponents.Appearance{Theme: "light", Palette: "rose", Panel: 80, Blur: 2, Window: 7, Bubbles: "classic", Glow: "off", AgentFont: "small"}, values)
}
