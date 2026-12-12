package web

import (
	"context"
	"fmt"

	"github.com/a-h/templ"

	"iworkflow/internal/core/components"
)

type appearanceKey struct{}

// AppearanceSource returns the saved look of the request. It runs while a document renders, so only pages that
// render the shell read it.
type AppearanceSource func(ctx context.Context) components.Appearance

// WithAppearance stores the source of the look in the request context. The preferences module installs it.
func WithAppearance(ctx context.Context, source AppearanceSource) context.Context {
	return context.WithValue(ctx, appearanceKey{}, source)
}

// AppearanceFrom returns the saved look of the request. ok is false when no source was installed.
func AppearanceFrom(ctx context.Context) (components.Appearance, bool) {
	source, ok := ctx.Value(appearanceKey{}).(AppearanceSource)
	if !ok || source == nil {
		return components.Appearance{}, false
	}
	return source(ctx), true
}

// themeInitScript resolves the system color scheme before first paint. The saved choice is already in the markup
// (data-theme-mode); only the "system" choice needs the browser's preference.
const themeInitScript = `(function(){var r=document.documentElement,c=r.getAttribute('data-theme-mode');` +
	`if(c!=='light'&&c!=='dark'){c=window.matchMedia('(prefers-color-scheme: dark)').matches?'dark':'light';}` +
	`r.setAttribute('data-theme',c);})();`

// appearanceAttrs are the attributes of <html> that express the saved look. They are rendered into the markup, so
// the first paint already shows the saved values.
func appearanceAttrs(look components.Appearance) templ.Attributes {
	attrs := templ.Attributes{
		"data-theme-mode": look.Theme,
		"data-bubbles":    look.Bubbles,
		"data-glow":       look.Glow,
		"style":           fmt.Sprintf("--glass-n:%d;--glass-blur-px:%dpx;--window-tint:%d", 100-look.Panel, look.Blur, 100-look.Window),
	}
	if look.Palette != "" && look.Palette != string(components.PaletteDefault) {
		attrs["data-palette"] = look.Palette
	}
	return attrs
}

// htmlAttrs returns the appearance attributes of the document, or none when no look was installed.
func htmlAttrs(ctx context.Context) templ.Attributes {
	look, ok := AppearanceFrom(ctx)
	if !ok {
		return nil
	}
	return appearanceAttrs(look)
}

// appearanceState is the saved look as JSON for the client script, which keeps it in memory and sends the full set
// on every save. Nothing else in the browser stores it.
func appearanceState(ctx context.Context) templ.Component {
	look, ok := AppearanceFrom(ctx)
	if !ok {
		return templ.NopComponent
	}
	return templ.JSONScript("appearance-state", look)
}
