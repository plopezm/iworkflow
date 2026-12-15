package components_test

import (
	"bytes"
	"context"
	htmlpkg "html"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
)

var savedLook = components.Appearance{Theme: "system", Palette: "default", Panel: 40, Blur: 9, Window: 10, Bubbles: "classic", Glow: "off"}

var limits = components.AppearanceLimits{
	Panel:  components.SliderLimits{Min: 0, Max: 80},
	Blur:   components.SliderLimits{Min: 0, Max: 30},
	Window: components.SliderLimits{Min: 0, Max: 90},
}

func renderAppearanceCard(t *testing.T, locale i18n.Locale) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
	var out bytes.Buffer
	require.NoError(t, components.AppearanceCard(savedLook, limits).Render(ctx, &out))
	return htmlpkg.UnescapeString(out.String())
}

func TestAppearanceCardOffersEveryCustomization(t *testing.T) {
	html := renderAppearanceCard(t, i18n.Es)

	for _, name := range []string{"panel", "blur", "window"} {
		require.Contains(t, html, `data-appearance-range="`+name+`"`)
	}
	for _, choice := range []string{"bubbles:rounded", "bubbles:classic", "agentFont:small", "agentFont:normal", "agentFont:large", "agentFont:xlarge", "glow:on", "glow:off"} {
		require.Contains(t, html, `data-appearance-choice="`+choice+`"`)
	}
	require.Contains(t, html, "data-appearance-reset")
	require.Contains(t, html, "Transparencia de paneles")
	require.Contains(t, html, "Tamaño del texto del agente")
}

func TestAppearanceCardRendersTheSavedValues(t *testing.T) {
	html := renderAppearanceCard(t, i18n.En)

	require.Regexp(t, regexp.MustCompile(`value="40"[^>]*data-appearance-range="panel"`), html)
	require.Regexp(t, regexp.MustCompile(`value="9"[^>]*data-appearance-range="blur"`), html)
	require.Regexp(t, regexp.MustCompile(`data-appearance-output="panel"[^>]*>40 %<`), html)
	require.Regexp(t, regexp.MustCompile(`data-appearance-output="blur"[^>]*>9 px<`), html)
	require.Regexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-appearance-choice="bubbles:classic"`), html)
	require.Regexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-appearance-choice="glow:off"`), html)
	require.NotRegexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-appearance-choice="bubbles:rounded"`), html)
}

func TestAppearanceSlidersTakeTheirBoundsFromTheOwningModule(t *testing.T) {
	html := renderAppearanceCard(t, i18n.En)

	require.Regexp(t, regexp.MustCompile(`min="0" max="80"[^>]*data-appearance-range="panel"`), html)
	require.Regexp(t, regexp.MustCompile(`min="0" max="30"[^>]*data-appearance-range="blur"`), html)
	require.Regexp(t, regexp.MustCompile(`min="0" max="90"[^>]*data-appearance-range="window"`), html)
}

// Each slider shows the unit of its range definition, so the rendered output and AppearanceRanges cannot drift apart.
func TestAppearanceSliderOutputShowsTheUnitOfItsRange(t *testing.T) {
	html := renderAppearanceCard(t, i18n.En)

	for _, slider := range components.AppearanceRanges(savedLook, limits) {
		require.Contains(t, html, `data-appearance-unit="`+slider.Unit+`"`, slider.Name)
		require.Contains(t, html, `>`+strconv.Itoa(slider.Value)+` `+slider.Unit+`<`, slider.Name)
	}
}

// The save-failure notice is in the card, hidden until the client reports a refused save, in every language.
func TestAppearanceCardKeepsTheSaveFailureNoticeHiddenInEveryLanguage(t *testing.T) {
	for locale, phrase := range map[i18n.Locale]string{
		i18n.En: "could not be saved",
		i18n.Es: "No se pudo guardar",
		i18n.Zh: "无法保存外观",
		i18n.De: "nicht gespeichert werden",
		i18n.Fr: "n'a pas pu être enregistrée",
	} {
		html := renderAppearanceCard(t, locale)
		require.Regexp(t, regexp.MustCompile(`<p[^>]*role="alert"[^>]*data-appearance-error[^>]*hidden[^>]*>[^<]*`+regexp.QuoteMeta(phrase)), html, string(locale))
	}
}

func TestAppearanceHelpSaysTheLookIsSavedInTheAppInEveryLanguage(t *testing.T) {
	for locale, phrase := range map[i18n.Locale]string{
		i18n.En: "saved in the app",
		i18n.Es: "se guardan en la aplicación",
		i18n.Zh: "保存在应用中",
		i18n.De: "in der App gespeichert",
		i18n.Fr: "enregistrés dans l'application",
	} {
		page := renderAppearanceCard(t, locale)
		require.Contains(t, page, phrase, string(locale))
		require.NotContains(t, page, "this device", string(locale))
	}
}
