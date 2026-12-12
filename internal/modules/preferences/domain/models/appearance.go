package models

import (
	"strings"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
)

// ThemeMode is the color scheme of the interface. System follows the operating system and is resolved by the browser.
type ThemeMode string

// Color schemes. The values are the stored form and the data-theme-mode attribute.
const (
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
	ThemeSystem ThemeMode = "system"
)

// ParseThemeMode accepts one of the three schemes, ignoring surrounding spaces. Anything else is rejected.
func ParseThemeMode(raw string) (ThemeMode, error) {
	switch mode := ThemeMode(strings.TrimSpace(raw)); mode {
	case ThemeLight, ThemeDark, ThemeSystem:
		return mode, nil
	default:
		return ThemeSystem, &domainerrors.InvalidThemeError{Value: raw}
	}
}

// Palette is the color theme. The default keeps the original look; the others override the accent and surfaces.
type Palette string

// Color themes. The values are the stored form and the data-palette attribute value.
const (
	PaletteDefault Palette = "default"
	PaletteOcean   Palette = "ocean"
	PaletteForest  Palette = "forest"
	PaletteSunset  Palette = "sunset"
	PaletteRose    Palette = "rose"
)

// AppearancePalettes lists the color themes in the order the settings offer them.
func AppearancePalettes() []Palette {
	return []Palette{PaletteDefault, PaletteOcean, PaletteForest, PaletteSunset, PaletteRose}
}

// ParsePalette returns the palette with the given name; an unknown name is the default palette.
func ParsePalette(raw string) Palette {
	name := strings.TrimSpace(raw)
	for _, palette := range AppearancePalettes() {
		if string(palette) == name {
			return palette
		}
	}
	return PaletteDefault
}

// BubbleStyle is the look of the chat messages.
type BubbleStyle string

// Chat message styles. Rounded is the default.
const (
	BubblesRounded BubbleStyle = "rounded"
	BubblesClassic BubbleStyle = "classic"
)

// ParseBubbleStyle returns the style with the given name; an unknown name is rounded.
func ParseBubbleStyle(raw string) BubbleStyle {
	if strings.TrimSpace(raw) == string(BubblesClassic) {
		return BubblesClassic
	}
	return BubblesRounded
}

// Glow is whether the accent color glows behind the interface.
type Glow string

// Accent glow states. On is the default.
const (
	GlowOn  Glow = "on"
	GlowOff Glow = "off"
)

// ParseGlow returns the glow state with the given name; an unknown name is on.
func ParseGlow(raw string) Glow {
	if strings.TrimSpace(raw) == string(GlowOff) {
		return GlowOff
	}
	return GlowOn
}

// Bounds is the allowed range of one slider and the value it starts with.
type Bounds struct {
	Min     int
	Max     int
	Default int
}

// Clamp keeps value inside the range.
func (b Bounds) Clamp(value int) int {
	return min(b.Max, max(b.Min, value))
}

// PanelBounds is the transparency of the glass panels, in percent.
func PanelBounds() Bounds { return Bounds{Min: 0, Max: 80, Default: 28} }

// BlurBounds is the blur behind the glass panels, in pixels.
func BlurBounds() Bounds { return Bounds{Min: 0, Max: 30, Default: 14} }

// WindowBounds is the transparency of the desktop window, in percent (desktop app only).
func WindowBounds() Bounds { return Bounds{Min: 0, Max: 90, Default: 42} }

// Appearance is the look the user chose. Its fields are only set through NewAppearance or DefaultAppearance,
// so every value is valid.
type Appearance struct {
	theme   ThemeMode
	palette Palette
	panel   int
	blur    int
	window  int
	bubbles BubbleStyle
	glow    Glow
}

// AppearanceInput is the settings as they were received or stored, before validation.
type AppearanceInput struct {
	Theme   string
	Palette string
	Panel   int
	Blur    int
	Window  int
	Bubbles string
	Glow    string
}

// NewAppearance validates the settings. The theme must be light, dark or system; numbers are clamped to their
// ranges, and an unknown palette, bubble style or glow state takes its default.
func NewAppearance(input AppearanceInput) (Appearance, error) {
	theme, err := ParseThemeMode(input.Theme)
	if err != nil {
		return Appearance{}, err
	}
	return Appearance{
		theme:   theme,
		palette: ParsePalette(input.Palette),
		panel:   PanelBounds().Clamp(input.Panel),
		blur:    BlurBounds().Clamp(input.Blur),
		window:  WindowBounds().Clamp(input.Window),
		bubbles: ParseBubbleStyle(input.Bubbles),
		glow:    ParseGlow(input.Glow),
	}, nil
}

// DefaultAppearance is the look of a fresh installation: system theme, default palette and the default sliders.
func DefaultAppearance() Appearance {
	return Appearance{
		theme:   ThemeSystem,
		palette: PaletteDefault,
		panel:   PanelBounds().Default,
		blur:    BlurBounds().Default,
		window:  WindowBounds().Default,
		bubbles: BubblesRounded,
		glow:    GlowOn,
	}
}

// Theme returns the color scheme.
func (a Appearance) Theme() ThemeMode { return a.theme }

// Palette returns the color theme.
func (a Appearance) Palette() Palette { return a.palette }

// Panel returns the transparency of the glass panels, in percent.
func (a Appearance) Panel() int { return a.panel }

// Blur returns the blur behind the glass panels, in pixels.
func (a Appearance) Blur() int { return a.blur }

// Window returns the transparency of the desktop window, in percent.
func (a Appearance) Window() int { return a.window }

// Bubbles returns the chat message style.
func (a Appearance) Bubbles() BubbleStyle { return a.bubbles }

// Glow returns the accent glow state.
func (a Appearance) Glow() Glow { return a.glow }
