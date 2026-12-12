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

func TestPaletteCardOffersEveryPaletteAndTheDefaultFirst(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	var out bytes.Buffer

	require.NoError(t, components.PaletteCard("default").Render(ctx, &out))

	html := out.String()
	for _, value := range []string{"default", "ocean", "forest", "sunset", "rose"} {
		require.Contains(t, html, `data-palette-choice="`+value+`"`)
	}
	require.Less(t, bytes.Index(out.Bytes(), []byte(`data-palette-choice="default"`)), bytes.Index(out.Bytes(), []byte(`data-palette-choice="ocean"`)))
	require.Contains(t, html, "Tema de color")
	require.Contains(t, html, "Predeterminado")
}

func TestPaletteCardMarksTheSavedPaletteOnly(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	var out bytes.Buffer

	require.NoError(t, components.PaletteCard("ocean").Render(ctx, &out))

	html := out.String()
	require.Regexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-palette-choice="ocean"`), html)
	require.Regexp(t, regexp.MustCompile(`aria-pressed="false"[^>]*data-palette-choice="rose"`), html)
	require.NotRegexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-palette-choice="rose"`), html)
}

func TestPaletteHelpSaysTheChoiceIsSavedInTheAppInEveryLanguage(t *testing.T) {
	for locale, phrase := range map[i18n.Locale]string{
		i18n.En: "saved in the app",
		i18n.Es: "se guarda en la aplicación",
		i18n.Zh: "保存在应用中",
		i18n.De: "in der App gespeichert",
		i18n.Fr: "enregistré dans l'application",
	} {
		ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
		var out bytes.Buffer

		require.NoError(t, components.PaletteCard("default").Render(ctx, &out))

		page := htmlpkg.UnescapeString(out.String())
		require.Contains(t, page, phrase, string(locale))
		require.NotContains(t, page, "this device", string(locale))
	}
}
