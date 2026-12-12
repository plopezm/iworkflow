package components_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
)

func TestAppearanceCardOffersEveryCustomization(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	var out bytes.Buffer

	require.NoError(t, components.AppearanceCard().Render(ctx, &out))
	html := out.String()

	for _, name := range []string{"panel", "blur", "window"} {
		require.Contains(t, html, `data-appearance-range="`+name+`"`)
	}
	for _, choice := range []string{"bubbles:rounded", "bubbles:classic", "glow:on", "glow:off"} {
		require.Contains(t, html, `data-appearance-choice="`+choice+`"`)
	}
	require.Contains(t, html, "data-appearance-reset")
	require.Contains(t, html, "Transparencia de paneles")
}

func TestAppearanceRangesStayInsideTheScriptLimits(t *testing.T) {
	limits := map[string][2]int{"panel": {0, 80}, "blur": {0, 30}, "window": {0, 90}}
	for _, slider := range components.AppearanceRanges() {
		require.Equal(t, limits[slider.Name], [2]int{slider.Min, slider.Max}, slider.Name)
		require.GreaterOrEqual(t, slider.Default, slider.Min)
		require.LessOrEqual(t, slider.Default, slider.Max)
	}
}
