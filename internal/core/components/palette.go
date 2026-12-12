package components

import "iworkflow/internal/core/i18n"

// Palette is a color theme. The default keeps the original look; the others override the accent and tint
// the surfaces through the data-palette attribute of the document.
type Palette string

// Color themes. The values are the stored form and the data-palette attribute value.
const (
	PaletteDefault Palette = "default"
	PaletteOcean   Palette = "ocean"
	PaletteForest  Palette = "forest"
	PaletteSunset  Palette = "sunset"
	PaletteRose    Palette = "rose"
)

// PaletteOption is one choice of the color theme selector.
type PaletteOption struct {
	Palette Palette
	Label   i18n.Msg
}

// PaletteOptions lists the color themes in the order the selector shows them.
func PaletteOptions() []PaletteOption {
	return []PaletteOption{
		{Palette: PaletteDefault, Label: msgPaletteDefault},
		{Palette: PaletteOcean, Label: msgPaletteOcean},
		{Palette: PaletteForest, Label: msgPaletteForest},
		{Palette: PaletteSunset, Label: msgPaletteSunset},
		{Palette: PaletteRose, Label: msgPaletteRose},
	}
}

var (
	msgPaletteTitle = i18n.Msg{En: "Color theme", Es: "Tema de color", Zh: "配色主题", De: "Farbdesign", Fr: "Thème de couleurs"}
	msgPaletteHelp  = i18n.Msg{
		En: "Colors of the interface. The change applies at once and is saved in the app, so every device shows it.",
		Es: "Colores de la interfaz. El cambio se aplica al instante y se guarda en la aplicación, así que se ve igual en todos los dispositivos.",
		Zh: "界面的颜色。更改会立即生效，并保存在应用中，所有设备显示相同。",
		De: "Farben der Oberfläche. Die Änderung gilt sofort und wird in der App gespeichert, daher auf allen Geräten gleich.",
		Fr: "Couleurs de l'interface. Le changement s'applique immédiatement et est enregistré dans l'application, donc identique sur tous les appareils.",
	}
	msgPaletteDefault = i18n.Msg{En: "Default", Es: "Predeterminado", Zh: "默认", De: "Standard", Fr: "Par défaut"}
	msgPaletteOcean   = i18n.Msg{En: "Ocean", Es: "Océano", Zh: "海洋", De: "Ozean", Fr: "Océan"}
	msgPaletteForest  = i18n.Msg{En: "Forest", Es: "Bosque", Zh: "森林", De: "Wald", Fr: "Forêt"}
	msgPaletteSunset  = i18n.Msg{En: "Sunset", Es: "Atardecer", Zh: "日落", De: "Sonnenuntergang", Fr: "Coucher de soleil"}
	msgPaletteRose    = i18n.Msg{En: "Rose", Es: "Rosa", Zh: "玫瑰", De: "Rose", Fr: "Rose"}
)
