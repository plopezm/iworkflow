package components

// ThemeMode is the color scheme the user chose. The saved value is sent to the server by web/static/js/ui.js.
type ThemeMode string

// Color schemes. The values are the stored form and the data-theme-choice value.
const (
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
	ThemeSystem ThemeMode = "system"
)

// ThemeToggleOption is one choice of the theme selector.
type ThemeToggleOption struct {
	Mode  ThemeMode
	Label string
}

// ThemeToggleOptions lists the choices in the order the selector shows them.
func ThemeToggleOptions(light, dark, auto string) []ThemeToggleOption {
	return []ThemeToggleOption{
		{Mode: ThemeLight, Label: light},
		{Mode: ThemeDark, Label: dark},
		{Mode: ThemeSystem, Label: auto},
	}
}

// ThemeToggleProps configures the light / dark / system selector. Selected is the saved mode.
type ThemeToggleProps struct {
	Selected ThemeMode
}

func themeChipClass(selected bool) string {
	if selected {
		return "chip chip-selected flex-1 justify-center"
	}
	return "chip flex-1 justify-center"
}
