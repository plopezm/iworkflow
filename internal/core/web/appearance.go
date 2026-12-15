package web

import (
	"context"
	"fmt"
	"sync"

	"github.com/a-h/templ"

	"iworkflow/internal/core/components"
)

type appearanceKey struct{}

// AppearanceSource returns the saved look of the request, with the ranges and defaults the browser checks it against.
// It runs at most once per request (see WithAppearance), and only for pages that render the shell or the settings.
type AppearanceSource func(ctx context.Context) components.AppearanceState

// appearanceMemo runs the source once per request and keeps its answer, so the document's attributes, its state block
// and a settings section rendered in the same request all read the same look, even if a save lands in between.
type appearanceMemo struct {
	source AppearanceSource
	once   sync.Once
	state  components.AppearanceState
}

// WithAppearance stores the source of the look in the request context. The preferences module installs it once per
// request; the source itself does not run until a page asks for the look.
func WithAppearance(ctx context.Context, source AppearanceSource) context.Context {
	return context.WithValue(ctx, appearanceKey{}, &appearanceMemo{source: source})
}

// AppearanceFrom returns the saved look of the request. ok is false when no source was installed.
func AppearanceFrom(ctx context.Context) (components.AppearanceState, bool) {
	memo, ok := ctx.Value(appearanceKey{}).(*appearanceMemo)
	if !ok || memo.source == nil {
		return components.AppearanceState{}, false
	}
	memo.once.Do(func() { memo.state = memo.source(ctx) })
	return memo.state, true
}

// themeInitScript resolves the system color scheme before first paint. The saved choice is already in the markup
// (data-theme-mode); only the "system" choice needs the browser's preference.
const themeInitScript = `(function(){var r=document.documentElement,c=r.getAttribute('data-theme-mode');` +
	`if(c!=='light'&&c!=='dark'){c=window.matchMedia('(prefers-color-scheme: dark)').matches?'dark':'light';}` +
	`r.setAttribute('data-theme',c);})();`

// opacityPercent turns a transparency the user chose, in percent, into the opacity the stylesheet reads: 100 minus the
// transparency. Every transparency slider goes through here, so the transform is written once.
func opacityPercent(transparency int) int {
	return 100 - transparency
}

// appearanceAttrs are the attributes of <html> that express the saved look. They are rendered into the markup, so
// the first paint already shows the saved values.
func appearanceAttrs(look components.Appearance) templ.Attributes {
	attrs := templ.Attributes{
		"data-theme-mode": look.Theme,
		"data-bubbles":    look.Bubbles,
		"data-glow":       look.Glow,
		"data-agent-font": look.AgentFont,
		"style": fmt.Sprintf("--glass-n:%d;--glass-blur-px:%dpx;--window-tint:%d",
			opacityPercent(look.Panel), look.Blur, opacityPercent(look.Window)),
	}
	if look.Palette != "" && look.Palette != string(components.PaletteDefault) {
		attrs["data-palette"] = look.Palette
	}
	return attrs
}

// htmlAttrs returns the appearance attributes of the document, or none when no look was installed.
func htmlAttrs(ctx context.Context) templ.Attributes {
	state, ok := AppearanceFrom(ctx)
	if !ok {
		return nil
	}
	return appearanceAttrs(state.Appearance)
}

// appearanceState is the saved look as JSON for the client script: the values, the slider ranges and the defaults.
// The client keeps the values in memory and sends the full set on every save. Nothing else in the browser stores it.
func appearanceState(ctx context.Context) templ.Component {
	state, ok := AppearanceFrom(ctx)
	if !ok {
		return templ.NopComponent
	}
	return templ.JSONScript("appearance-state", state)
}
