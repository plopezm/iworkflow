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
var savedLook = components.Appearance{Theme: "dark", Palette: "ocean", Panel: 40, Blur: 8, Window: 10, Bubbles: "classic", Glow: "off", AgentFont: "xlarge"}

// savedState wraps the look with the ranges and defaults a module supplies.
func savedState(look components.Appearance) components.AppearanceState {
	return components.AppearanceState{
		Appearance: look,
		Limits: components.AppearanceLimits{
			Panel:  components.SliderLimits{Min: 0, Max: 80},
			Blur:   components.SliderLimits{Min: 0, Max: 30},
			Window: components.SliderLimits{Min: 0, Max: 90},
		},
		Defaults: components.Appearance{Theme: "system", Palette: "default", Panel: 28, Blur: 14, Window: 42, Bubbles: "rounded", Glow: "on", AgentFont: "normal"},
	}
}

func withLook(look components.Appearance) context.Context {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.De, Chosen: true})
	return web.WithAppearance(ctx, func(context.Context) components.AppearanceState { return savedState(look) })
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
	// The style is checked property by property: templ decides the separator and the trailing semicolon.
	require.Contains(t, html, `style="`)
	require.Contains(t, html, "--glass-n:60")
	require.Contains(t, html, "--glass-blur-px:8px")
	require.Contains(t, html, "--window-tint:90")
}

func TestShellSendsTheSavedLookToTheClientAsJSON(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.Contains(t, html, `id="appearance-state"`)
	require.Contains(t, html, `"theme":"dark"`)
	require.Contains(t, html, `"panel":40`)
	require.Contains(t, html, `"window":10`)
}

// The client validates a stored state against the ranges and defaults carried in the same block.
func TestShellStateCarriesTheRangesAndTheDefaults(t *testing.T) {
	html := renderShell(t, withLook(savedLook))

	require.Contains(t, html, `"limits":{"panel":{"min":0,"max":80},"blur":{"min":0,"max":30},"window":{"min":0,"max":90}}`)
	require.Contains(t, html, `"defaults":{"theme":"system","palette":"default","panel":28,"blur":14,"window":42,"bubbles":"rounded","glow":"on","agentFont":"normal"}`)
}

// The source runs once per request: the document attributes, the state block and a settings section rendered in the
// same request read the same answer, even when the stored look changes between the reads.
func TestTheLookIsReadOnceForAllTheReadersOfARequest(t *testing.T) {
	reads := 0
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	ctx = web.WithAppearance(ctx, func(context.Context) components.AppearanceState {
		reads++
		return savedState(components.Appearance{Theme: "light", Palette: "default", Panel: 10, Blur: 1, Window: 2, Bubbles: "rounded", Glow: "on"})
	})

	html := renderShell(t, ctx)
	state, ok := web.AppearanceFrom(ctx)

	require.Equal(t, 1, reads)
	require.True(t, ok)
	require.Equal(t, "light", state.Theme)
	require.Contains(t, html, `data-theme-mode="light"`)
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
