package components_test

import (
	"bytes"
	"context"
	htmlpkg "html"
	"regexp"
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
	for _, choice := range []string{"bubbles:rounded", "bubbles:classic", "glow:on", "glow:off"} {
		require.Contains(t, html, `data-appearance-choice="`+choice+`"`)
	}
	require.Contains(t, html, "data-appearance-reset")
	require.Contains(t, html, "Transparencia de paneles")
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
