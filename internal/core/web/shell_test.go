package web_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
)

// savedLook is a look that differs from every default, so the rendered attributes prove where they came from.
var savedLook = components.Appearance{Theme: "dark", Palette: "ocean", Panel: 40, Blur: 8, Window: 10, Bubbles: "classic", Glow: "off"}

func withLook(look components.Appearance) context.Context {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.De, Chosen: true})
	return web.WithAppearance(ctx, func(context.Context) components.Appearance { return look })
}

func renderShell(t *testing.T, ctx context.Context) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, web.Shell("Board").Render(ctx, &out)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
	return out.String()
}

func TestShellSetsLanguageTitleAndAssets(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.Contains(t, html, `<html lang="de"`)
	require.Contains(t, html, "<title>Board</title>")
	require.Contains(t, html, `/static/app.css`)
	require.Contains(t, html, `/static/css/search-highlight.css`, "the CSS Custom Highlight rules live outside Tailwind")
	require.Contains(t, html, `/static/vendor/htmx.min.js`)
}

func TestShellDeclaresTheSameOriginManifestWithoutCORSMode(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.Contains(t, html, `<link rel="manifest" href="/static/manifest.webmanifest">`)
	require.NotContains(t, html, "use-credentials")
}

func TestShellRendersTheSavedLookIntoTheFirstPaint(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.Contains(t, html, `data-theme-mode="dark"`)
	require.Contains(t, html, `data-palette="ocean"`)
	require.Contains(t, html, `data-bubbles="classic"`)
	require.Contains(t, html, `data-glow="off"`)
	require.Contains(t, html, `style="--glass-n:60;--glass-blur-px:8px;--window-tint:90;"`)
}

func TestShellSendsTheSavedLookToTheClientAsJSON(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.Contains(t, html, `id="appearance-state"`)
	require.Contains(t, html, `"theme":"dark"`)
	require.Contains(t, html, `"panel":40`)
	require.Contains(t, html, `"window":10`)
}

func TestShellLeavesTheDefaultPaletteWithoutAnAttribute(t *testing.T) {
	look := savedLook
	look.Palette = "default"

	html := renderShell(t, withLook(look))

	require.NotContains(t, html, "data-palette=")
	require.Contains(t, html, `data-theme-mode="dark"`)
}

func TestShellWithoutAnInstalledLookRendersNoStoredValues(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})

	html := renderShell(t, ctx)

	require.NotContains(t, html, "data-theme-mode=")
	require.NotContains(t, html, "--glass-n")
	require.NotContains(t, html, `id="appearance-state"`)
	require.Contains(t, html, "data-theme", "the init script still resolves the system scheme")
}

func TestShellInitScriptNeverTouchesBrowserStorage(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.NotContains(t, html, "localStorage")
	require.NotContains(t, html, "sessionStorage")
	require.NotContains(t, html, "pi-theme")
	require.NotContains(t, html, "pi-palette")
	require.NotContains(t, html, "pi-appearance")
	require.Contains(t, html, "prefers-color-scheme: dark", "the system choice is still resolved in the browser")
}
