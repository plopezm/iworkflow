package components_test

import (
	"bytes"
	"context"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
)

func TestThemeCardMarksTheSavedModeOnly(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	var out bytes.Buffer

	require.NoError(t, components.ThemeCard(components.ThemeLight).Render(ctx, &out))

	html := out.String()
	for _, mode := range []string{"light", "dark", "system"} {
		require.Contains(t, html, `data-theme-choice="`+mode+`"`)
	}
	require.Contains(t, html, "Theme")
	require.Regexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-theme-choice="light"`), html)
	require.NotRegexp(t, regexp.MustCompile(`aria-pressed="true"[^>]*data-theme-choice="dark"`), html)
}
