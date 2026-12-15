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

// ParseThemeMode is the strict parser: it accepts one of the three schemes, ignoring surrounding spaces. Anything
// else returns the zero ThemeMode and an InvalidThemeError.
func ParseThemeMode(raw string) (ThemeMode, error) {
	switch mode := ThemeMode(strings.TrimSpace(raw)); mode {
	case ThemeLight, ThemeDark, ThemeSystem:
		return mode, nil
	default:
		return "", &domainerrors.InvalidThemeError{Value: raw}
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

// PaletteOrDefault is the lenient parser: it returns the palette with the given name, and an unknown name becomes
// the default palette. Use ParseThemeMode when a wrong value must be reported.
func PaletteOrDefault(raw string) Palette {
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

// BubbleStyleOrDefault is the lenient parser: an unknown name becomes rounded, the default style.
func BubbleStyleOrDefault(raw string) BubbleStyle {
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

// GlowOrDefault is the lenient parser: an unknown state becomes on, the default.
func GlowOrDefault(raw string) Glow {
	if strings.TrimSpace(raw) == string(GlowOff) {
		return GlowOff
	}
	return GlowOn
}

// FontSize is the size of the text of the agent's replies in the chat. Normal is the default.
type FontSize string

// Agent text sizes. The values are the stored form and the data-agent-font attribute value.
const (
	FontSmall  FontSize = "small"
	FontNormal FontSize = "normal"
	FontLarge  FontSize = "large"
	FontXLarge FontSize = "xlarge"
)

// FontSizeOrDefault is the lenient parser: an unknown name, such as the empty one of a look saved before this
// setting existed, becomes normal, the default.
func FontSizeOrDefault(raw string) FontSize {
	switch size := FontSize(strings.TrimSpace(raw)); size {
	case FontSmall, FontNormal, FontLarge, FontXLarge:
		return size
	default:
		return FontNormal
	}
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

// The slider ranges. Each upper limit keeps the glass readable: the panel keeps at least 20% opacity so its text
// keeps a backdrop, the blur stops at 30 px, and the window keeps at least 10% opacity so it stays visible. The
// values are package-level and never change at runtime, so the accessors return copies without rebuilding them.
var (
	panelBounds  = Bounds{Min: 0, Max: 80, Default: 28}
	blurBounds   = Bounds{Min: 0, Max: 30, Default: 14}
	windowBounds = Bounds{Min: 0, Max: 90, Default: 42}
)

// PanelBounds is the transparency of the glass panels, in percent.
func PanelBounds() Bounds { return panelBounds }

// BlurBounds is the blur behind the glass panels, in pixels.
func BlurBounds() Bounds { return blurBounds }

// WindowBounds is the transparency of the desktop window, in percent (desktop app only).
func WindowBounds() Bounds { return windowBounds }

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
	font    FontSize
}

// AppearanceInput is the settings as they were received or stored, before validation. Its JSON names are the stored
// form, so storage marshals and unmarshals this struct and cannot drift from the fields.
type AppearanceInput struct {
	Theme   string `json:"theme"`
	Palette string `json:"palette"`
	Panel   int    `json:"panel"`
	Blur    int    `json:"blur"`
	Window  int    `json:"window"`
	Bubbles string `json:"bubbles"`
	Glow    string `json:"glow"`
	// AgentFont is the size of the agent replies. Looks saved before it existed lack it and read as normal.
	AgentFont string `json:"agentFont"`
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
		palette: PaletteOrDefault(input.Palette),
		panel:   PanelBounds().Clamp(input.Panel),
		blur:    BlurBounds().Clamp(input.Blur),
		window:  WindowBounds().Clamp(input.Window),
		bubbles: BubbleStyleOrDefault(input.Bubbles),
		glow:    GlowOrDefault(input.Glow),
		font:    FontSizeOrDefault(input.AgentFont),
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
		font:    FontNormal,
	}
}

// Input returns the look as the settings input it validates from. Storage uses it, so the stored form is always the
// full field list of the look.
func (a Appearance) Input() AppearanceInput {
	return AppearanceInput{
		Theme:     string(a.theme),
		Palette:   string(a.palette),
		Panel:     a.panel,
		Blur:      a.blur,
		Window:    a.window,
		Bubbles:   string(a.bubbles),
		Glow:      string(a.glow),
		AgentFont: string(a.font),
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

// AgentFont returns the size of the agent replies.
func (a Appearance) AgentFont() FontSize { return a.font }

// Glow returns the accent glow state.
func (a Appearance) Glow() Glow { return a.glow }
